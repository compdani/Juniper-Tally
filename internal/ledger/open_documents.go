package ledger

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// ContactCurrency keys a balance by contact record and currency code.
type ContactCurrency struct{ Contact, Currency string }

// ControlBalances sums each contact's posted receivable or payable lines
// through asOf, per currency and in that currency's cents. Money owed is
// positive. An empty contact returns every contact.
func ControlBalances(ctx context.Context, app core.App, company *core.Record, kind AgingKind, contact, asOf string) (map[ContactCurrency]int64, error) {
	subtype, sign := "accounts_receivable", int64(1)
	if kind == AgingPayable {
		subtype, sign = "accounts_payable", -1
	}
	home := normalizedCompanyHomeCurrency(company)
	var rows []struct {
		Contact  string `db:"contact"`
		Currency string `db:"currency"`
		Cents    int64  `db:"cents"`
	}
	// Include both sides of a void. The original and reversing journal remain posted.
	err := app.DB().NewQuery(`
		SELECT contact, currency, SUM(CASE WHEN currency = {:home}
			THEN CAST(debit_cents AS INTEGER) - CAST(credit_cents AS INTEGER)
			ELSE CAST(foreign_debit_cents AS INTEGER) - CAST(foreign_credit_cents AS INTEGER) END) AS cents
		FROM (
			SELECT l.contact, l.debit_cents, l.credit_cents, l.foreign_debit_cents, l.foreign_credit_cents,
				UPPER(COALESCE(NULLIF(l.currency_code, ''), NULLIF(a.currency_code, ''), {:home})) AS currency
			FROM journal_lines l
			JOIN journal_entries j ON j.id = l.journal_entry AND j.company = l.company
			JOIN accounts a ON a.id = l.account AND a.company = l.company
			JOIN contacts c ON c.id = l.contact AND c.company = l.company
			WHERE l.company = {:company} AND a.subtype = {:subtype} AND j.is_posted = 1
			  AND j.entry_date <= {:as_of} AND ({:contact} = '' OR l.contact = {:contact})
		) GROUP BY contact, currency`).Bind(dbx.Params{
		"company": company.Id, "subtype": subtype, "home": home, "contact": contact, "as_of": asOf,
	}).WithContext(ctx).All(&rows)
	if err != nil {
		return nil, fmt.Errorf("sum %s balances: %w", kind, err)
	}
	out := make(map[ContactCurrency]int64, len(rows))
	for _, row := range rows {
		out[ContactCurrency{row.Contact, row.Currency}] = row.Cents * sign
	}
	return out, nil
}

// UnusedCredit is how much of a contact's open invoices is covered by payments
// and credit memos that aren't applied to anything. owed comes from
// ControlBalances. A contact without receivable lines has no credit.
func UnusedCredit(owed map[ContactCurrency]int64, contact, currency string, open int64) int64 {
	balance, ok := owed[ContactCurrency{Contact: contact, Currency: currency}]
	if !ok {
		return 0
	}
	return max(0, open-balance)
}

// NetInvoice is an open invoice's balance and the unused credit that covers
// part or all of it.
type NetInvoice struct {
	Balance, Credit int64
}

// Due is what the customer still has to pay on the invoice.
func (n NetInvoice) Due() int64 { return n.Balance - n.Credit }

// InvoicesAfterCredit nets the open invoices of one contact, or of every
// contact, against their unused credit. The oldest invoice uses it first, as
// when settled balances are closed. Keys are invoice record IDs.
func InvoicesAfterCredit(ctx context.Context, app core.App, company *core.Record, contact string) (map[string]NetInvoice, error) {
	home := normalizedCompanyHomeCurrency(company)
	var rows []struct {
		ID       string `db:"id"`
		Contact  string `db:"contact"`
		Currency string `db:"currency"`
		Balance  int64  `db:"balance"`
	}
	err := app.DB().NewQuery(`
		SELECT id, contact, UPPER(COALESCE(NULLIF(TRIM(currency_code), ''), {:home})) AS currency,
			CAST(total_cents AS INTEGER) - CAST(amount_paid_cents AS INTEGER) - COALESCE(CAST(reconciled_cents AS INTEGER), 0) AS balance
		FROM invoices
		WHERE company = {:company} AND deleted_at = '' AND status IN ('posted', 'partial')
		  AND ({:contact} = '' OR contact = {:contact})
		ORDER BY invoice_date, public_id
	`).Bind(dbx.Params{"company": company.Id, "home": home, "contact": contact}).WithContext(ctx).All(&rows)
	if err != nil {
		return nil, fmt.Errorf("load open invoices: %w", err)
	}
	owed, err := ControlBalances(ctx, app, company, AgingReceivable, contact, "9999-12-31")
	if err != nil {
		return nil, err
	}
	credit := map[ContactCurrency]int64{}
	for _, row := range rows {
		credit[ContactCurrency{row.Contact, row.Currency}] += max(0, row.Balance)
	}
	for key, open := range credit {
		credit[key] = UnusedCredit(owed, key.Contact, key.Currency, open)
	}
	out := make(map[string]NetInvoice, len(rows))
	for _, row := range rows {
		if row.Balance <= 0 {
			continue
		}
		key := ContactCurrency{row.Contact, row.Currency}
		used := min(credit[key], row.Balance)
		credit[key] -= used
		out[row.ID] = NetInvoice{Balance: row.Balance, Credit: used}
	}
	return out, nil
}

// OpenDocument is an invoice or vendor bill with a balance on a given date, in
// the document's own currency.
type OpenDocument struct {
	ID         int64  `db:"doc_id"`
	Contact    string `db:"contact"`
	ContactID  int64  `db:"contact_id"`
	JournalID  int64  `db:"journal_id"`
	Name       string `db:"name"`
	Number     string `db:"doc_no"`
	Date       string `db:"doc_date"`
	Due        string `db:"due_date"`
	Currency   string `db:"currency_code"`
	Rate       string `db:"fx_rate"`
	Paid       Cents  `db:"paid"`
	Total      Cents  `db:"total"`
	Reconciled Cents  `db:"reconciled"`
	Balance    Cents
}

// OpenDocumentsAsOf lists the documents that were open at the end of asOf. What
// happened later is undone: a document or payment voided after that date still
// counts, a payment dated after it doesn't, and a balance closed against
// credit counts only as far as the ledger held that credit.
func OpenDocumentsAsOf(ctx context.Context, app core.App, company *core.Record, kind AgingKind, asOf string) ([]OpenDocument, error) {
	domain := invoiceReconciliation
	link, linkDoc, payments, linkPayment, paymentDate := CollectionReceiptApplications, "invoice", CollectionCustomerReceipts, "customer_receipt", "receipt_date"
	filter := ""
	if kind == AgingPayable {
		domain = billReconciliation
		link, linkDoc, payments, linkPayment, paymentDate = CollectionBillPaymentApplications, "bill", CollectionBillPayments, "bill_payment", "payment_date"
		filter = " AND d.bill_type = 'vendor'"
	}
	applied := func(condition string) string {
		return `COALESCE((SELECT SUM(CAST(ap.amount_cents AS INTEGER))
			FROM ` + link + ` ap
			JOIN ` + payments + ` p ON p.id = ap.` + linkPayment + ` AND p.company = ap.company
			LEFT JOIN journal_entries pj ON pj.id = p.journal_entry AND pj.company = p.company
			LEFT JOIN journal_entries pr ON pr.id = pj.reversed_by_entry AND pr.company = p.company
			WHERE ap.company = d.company AND ap.` + linkDoc + ` = d.id AND COALESCE(p.deleted_at, '') = '' AND ` + condition + `), 0)`
	}
	paid := `MAX(0, CAST(d.amount_paid_cents AS INTEGER) - ` +
		applied("p.status = 'posted' AND p."+paymentDate+" > {:as_of}") + ` + ` +
		applied("p.status = 'voided' AND p."+paymentDate+" <= {:as_of} AND pr.entry_date > {:as_of}") + `)`
	var docs []OpenDocument
	err := app.DB().NewQuery(`
		SELECT * FROM (
			SELECT d.public_id AS doc_id, d.contact, COALESCE(c.public_id, 0) AS contact_id,
				COALESCE(j.public_id, 0) AS journal_id, COALESCE(c.display_name, '(unknown)') AS name,
				d.` + domain.number + ` AS doc_no, d.` + domain.date + ` AS doc_date, d.due_date,
				d.currency_code, d.fx_rate, ` + paid + ` AS paid,
				CAST(d.total_cents AS INTEGER) AS total, CAST(d.reconciled_cents AS INTEGER) AS reconciled
			FROM ` + domain.collection + ` d
			LEFT JOIN contacts c ON c.id = d.contact AND c.company = d.company
			LEFT JOIN journal_entries j ON j.id = d.journal_entry AND j.company = d.company AND j.is_posted = TRUE
			LEFT JOIN journal_entries r ON r.id = j.reversed_by_entry AND r.company = d.company
			WHERE d.company = {:company} AND d.` + domain.date + ` <= {:as_of} AND COALESCE(d.deleted_at, '') = ''` + filter + `
				AND (d.status IN ('posted', 'partial', 'paid') OR (d.status = 'voided' AND r.entry_date > {:as_of}))
		) WHERE total > paid
		ORDER BY doc_date, doc_id`).Bind(dbx.Params{"company": company.Id, "as_of": asOf}).WithContext(ctx).All(&docs)
	if err != nil {
		return nil, fmt.Errorf("query open %s documents: %w", kind, err)
	}
	if asOf < string(companyToday(company, time.Now())) {
		if err := dateReconciledCredit(ctx, app, company, kind, asOf, docs); err != nil {
			return nil, err
		}
	}
	open := docs[:0]
	for _, doc := range docs {
		doc.Balance = doc.Total - doc.Paid - doc.Reconciled
		if doc.Balance > 0 {
			open = append(open, doc)
		}
	}
	return open, nil
}

// dateReconciledCredit cuts closed balances back to the credit each contact had
// at asOf, oldest document first, the order closing uses.
func dateReconciledCredit(ctx context.Context, app core.App, company *core.Record, kind AgingKind, asOf string, docs []OpenDocument) error {
	home := normalizedCompanyHomeCurrency(company)
	keyOf := func(doc OpenDocument) ContactCurrency {
		currency := strings.ToUpper(strings.TrimSpace(doc.Currency))
		if currency == "" {
			currency = home
		}
		return ContactCurrency{doc.Contact, currency}
	}
	credit := map[ContactCurrency]int64{}
	closed := false
	for _, doc := range docs {
		credit[keyOf(doc)] += int64(doc.Total - doc.Paid)
		closed = closed || doc.Reconciled != 0
	}
	if !closed {
		return nil
	}
	ledgerBalances, err := ControlBalances(ctx, app, company, kind, "", asOf)
	if err != nil {
		return err
	}
	for key := range credit {
		credit[key] = max(0, credit[key]-ledgerBalances[key])
	}
	for i := range docs {
		key := keyOf(docs[i])
		docs[i].Reconciled = min(docs[i].Reconciled, Cents(credit[key]))
		credit[key] -= int64(docs[i].Reconciled)
	}
	return nil
}
