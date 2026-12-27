package ledger

import (
	"context"
	"fmt"
	"slices"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
)

type reconciliationDomain struct {
	collection, resource, date, number, subtype, eligibility string
	normalSign                                               int64
}

var (
	invoiceReconciliation = reconciliationDomain{CollectionInvoices, "invoice", "invoice_date", "invoice_no", "accounts_receivable", "", 1}
	billReconciliation    = reconciliationDomain{CollectionBills, "bill", "bill_date", "bill_no", "accounts_payable", " && bill_type = 'vendor'", -1}
)

type ReconciliationResult struct {
	Documents int   `json:"documents"`
	Cents     int64 `json:"cents"`
}

func documentOpenCents(doc *core.Record) int64 {
	return doc.GetInt64("total_cents") - doc.GetInt64("amount_paid_cents") - doc.GetInt64("reconciled_cents")
}

func updateSettlementStatus(doc *core.Record) {
	switch {
	case documentOpenCents(doc) <= 0:
		doc.Set("status", "paid")
	case doc.GetInt64("amount_paid_cents")+doc.GetInt64("reconciled_cents") > 0:
		doc.Set("status", "partial")
	default:
		doc.Set("status", "posted")
	}
}

// ReconcileDocuments closes a selected invoice or vendor bill, or the company
// book in oldest-first order when publicID is zero.
func (s *Service) ReconcileDocuments(ctx context.Context, actor *access.Principal, companyID string, kind AgingKind, publicID int64) (ReconciliationResult, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return ReconciliationResult{}, access.ErrInvalidActor
	}
	var domain reconciliationDomain
	var options access.CompanyAuthOptions
	switch kind {
	case AgingReceivable:
		domain, options = invoiceReconciliation, salesARAuthOptions
	case AgingPayable:
		domain, options = billReconciliation, purchasingAPAuthOptions
	default:
		return ReconciliationResult{}, ErrInvalidCommand
	}
	if err := contextErr(ctx); err != nil {
		return ReconciliationResult{}, err
	}
	if publicID == 0 {
		options = access.CompanyAuthOptions{
			AllowedAudiences: []access.ActorKind{access.ActorStaff},
			AllSections:      []auth.Section{auth.SectionReports},
		}
	}
	var result ReconciliationResult
	err := s.app.RunInTransaction(func(tx core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(tx, actor, companyID, options)
		if err != nil {
			return err
		}
		var contact string
		if publicID != 0 {
			doc, err := findCompanyRecordByPublicID(tx, domain.collection, tenant.Company.Id, publicID)
			if err != nil {
				return err
			}
			contact = doc.GetString("contact")
			if contact == "" {
				return nil
			}
		}
		result, err = domain.reconcileInTx(ctx, tx, tenant, contact, publicID, time.Now().UTC(), false)
		return err
	})
	if err != nil {
		return ReconciliationResult{}, err
	}
	return result, nil
}

type documentReconciliationDelta struct {
	document *core.Record
	cents    int64
}

func (d reconciliationDomain) reconciliationDeltas(ctx context.Context, tx core.App, company *core.Record, contact string, documentID int64, now time.Time, release bool) ([]documentReconciliationDelta, error) {
	params := dbx.Params{"company": company.Id, "contact": contact}
	statusFilter := "(status = 'posted' || status = 'partial')"
	if release {
		statusFilter = "(status = 'posted' || status = 'partial' || status = 'paid')"
	}
	filter := "company = {:company} && deleted_at = '' && contact != '' && " + statusFilter + d.eligibility
	if contact != "" {
		filter += " && contact = {:contact}"
	}
	docs, err := tx.FindRecordsByFilter(d.collection, filter, d.date+",public_id", 0, 0, params)
	if err != nil || len(docs) == 0 {
		return nil, err
	}
	if release && !slices.ContainsFunc(docs, func(doc *core.Record) bool { return doc.GetInt64("reconciled_cents") > 0 }) {
		return nil, nil
	}
	asOf := string(companyToday(company, now))
	var controls int
	err = tx.DB().NewQuery("SELECT COUNT(*) FROM accounts WHERE company = {:company} AND subtype = {:subtype}").
		Bind(dbx.Params{"company": company.Id, "subtype": d.subtype}).WithContext(ctx).Row(&controls)
	if err != nil || controls == 0 {
		return nil, err
	}
	kind := AgingReceivable
	if d.normalSign < 0 {
		kind = AgingPayable
	}
	gl, err := ControlBalances(ctx, tx, company, kind, contact, asOf)
	if err != nil {
		return nil, err
	}
	// A credit only settles documents in its own currency.
	keyOf := func(doc *core.Record) ContactCurrency {
		return ContactCurrency{doc.GetString("contact"), effectiveBillCurrency(company, doc)}
	}
	future := func(doc *core.Record) bool { return doc.GetString(d.date) > asOf }
	open, settled := make(map[ContactCurrency]int64), make(map[ContactCurrency]int64)
	for _, doc := range docs {
		// The ledger balance stops today, so a later document isn't in it.
		if future(doc) {
			continue
		}
		key := keyOf(doc)
		open[key] += documentOpenCents(doc)
		settled[key] += doc.GetInt64("reconciled_cents")
	}
	for key, amount := range open {
		if release {
			gross := amount + settled[key]
			open[key] = settled[key] - max(0, gross-gl[key])
		} else {
			open[key] = amount - gl[key]
		}
	}
	if release {
		slices.Reverse(docs)
	}
	var changes []documentReconciliationDelta
	for _, doc := range docs {
		if documentID != 0 && doc.GetInt64("public_id") != documentID {
			continue
		}
		if future(doc) {
			if settled := doc.GetInt64("reconciled_cents"); release && settled > 0 {
				changes = append(changes, documentReconciliationDelta{document: doc, cents: -settled})
			}
			continue
		}
		key := keyOf(doc)
		limit := documentOpenCents(doc)
		if release {
			limit = doc.GetInt64("reconciled_cents")
		}
		amount := min(open[key], limit)
		if amount <= 0 {
			continue
		}
		delta := amount
		if release {
			delta = -amount
		}
		changes = append(changes, documentReconciliationDelta{document: doc, cents: delta})
		open[key] -= amount
	}
	return changes, nil
}

func (d reconciliationDomain) reconcileInTx(ctx context.Context, tx core.App, tenant *access.AuthorizedTenant, contact string, documentID int64, now time.Time, release bool) (ReconciliationResult, error) {
	changes, err := d.reconciliationDeltas(ctx, tx, tenant.Company, contact, documentID, now, release)
	if err != nil {
		return ReconciliationResult{}, err
	}
	var result ReconciliationResult
	for _, change := range changes {
		doc, delta := change.document, change.cents
		value := doc.GetInt64("reconciled_cents") + delta
		doc.Set("reconciled_cents", value)
		updateSettlementStatus(doc)
		if err := tx.Save(doc); err != nil {
			return ReconciliationResult{}, fmt.Errorf("update %s reconciliation: %w", d.resource, err)
		}
		if err := writeDocumentAuditRow(tx, tenant, now, d.resource+".reconciled", d.resource, doc.Id, map[string]any{
			d.number: doc.GetString(d.number), "reconciled_cents": delta, "reconciled_total_cents": value,
			"released": release, "new_status": doc.GetString("status"),
		}); err != nil {
			return ReconciliationResult{}, err
		}
		result.Documents++
		if delta < 0 {
			delta = -delta
		}
		result.Cents += delta
	}
	return result, nil
}

func (d reconciliationDomain) releaseInTx(ctx context.Context, tx core.App, tenant *access.AuthorizedTenant, contact string, now time.Time) error {
	if contact == "" {
		return nil
	}
	_, err := d.reconcileInTx(ctx, tx, tenant, contact, 0, now, true)
	return err
}

// prepareSettledEditInTx runs before an edited document is saved. A document
// with live payments keeps its contact and currency. Automatic reconciliation
// only follows the contact's credit, so it is cut back to what still fits.
func (d reconciliationDomain) prepareSettledEditInTx(tx core.App, tenant *access.AuthorizedTenant, doc *core.Record, paid int64) error {
	before := doc.Original()
	moved := before.GetString("contact") != doc.GetString("contact") || before.GetString("bill_type") != doc.GetString("bill_type")
	if paid > 0 {
		if moved {
			return fmt.Errorf("%w: Payments are applied to this %s, so its contact can't change. Remove the payments first.", ErrInvalidDocument, d.resource)
		}
		if effectiveBillCurrency(tenant.Company, before) != effectiveBillCurrency(tenant.Company, doc) {
			return fmt.Errorf("%w: Payments are applied to this %s, so its currency can't change. Remove the payments first.", ErrInvalidDocument, d.resource)
		}
	}
	reconciled := doc.GetInt64("reconciled_cents")
	keep := max(0, min(reconciled, doc.GetInt64("total_cents")-paid))
	if moved {
		keep = 0
	}
	if keep == reconciled {
		return nil
	}
	doc.Set("reconciled_cents", keep)
	return writeDocumentAuditRow(tx, tenant, time.Now().UTC(), d.resource+".reconciled", d.resource, doc.Id, map[string]any{
		d.number: doc.GetString(d.number), "reconciled_cents": keep - reconciled, "reconciled_total_cents": keep, "released": true,
	})
}

type controlContact struct {
	Contact string `db:"contact"`
	Subtype string `db:"subtype"`
}

// journalControlContacts looks up the counterparty on control lines. The payee
// on the cheque header can differ from the contact on a journal line.
func journalControlContacts(tx core.App, companyID, journalID string) ([]controlContact, error) {
	var contacts []controlContact
	if journalID == "" {
		return nil, nil
	}
	err := tx.DB().NewQuery(`
		SELECT DISTINCT l.contact, a.subtype
		FROM journal_lines l JOIN accounts a ON a.id = l.account AND a.company = l.company
		WHERE l.company = {:company} AND l.journal_entry = {:journal}
		  AND l.contact != '' AND a.subtype IN ('accounts_receivable', 'accounts_payable')
		ORDER BY a.subtype, l.contact`).Bind(dbx.Params{"company": companyID, "journal": journalID}).All(&contacts)
	return contacts, err
}

func releaseJournalReconciliation(ctx context.Context, tx core.App, tenant *access.AuthorizedTenant, journalID string, now time.Time) error {
	contacts, err := journalControlContacts(tx, tenant.Company.Id, journalID)
	if err != nil {
		return err
	}
	return releaseControlContacts(ctx, tx, tenant, contacts, now)
}

// releaseEditedJournal runs after a posted journal is rewritten. The credit may
// have shrunk, or moved from one of the contacts it had before.
func releaseEditedJournal(tx core.App, tenant *access.AuthorizedTenant, before []controlContact, journalID string, now time.Time) error {
	contacts, err := journalControlContacts(tx, tenant.Company.Id, journalID)
	if err != nil {
		return err
	}
	for _, row := range before {
		if !slices.Contains(contacts, row) {
			contacts = append(contacts, row)
		}
	}
	return releaseControlContacts(context.Background(), tx, tenant, contacts, now)
}

func releaseControlContacts(ctx context.Context, tx core.App, tenant *access.AuthorizedTenant, contacts []controlContact, now time.Time) error {
	for _, row := range contacts {
		domain := invoiceReconciliation
		if row.Subtype == billReconciliation.subtype {
			domain = billReconciliation
		}
		if err := domain.releaseInTx(ctx, tx, tenant, row.Contact, now); err != nil {
			return err
		}
	}
	return nil
}
