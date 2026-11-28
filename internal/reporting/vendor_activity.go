package reporting

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/ledger"
)

var vendorDocuments = map[string]struct{ label, table, number string }{
	"bill":             {"Bill", "bills", "bill_no"},
	"bill_payment":     {"Bill Payment", "bill_payments", "payment_no"},
	"cheque":           {"Cheque", "cheques", "cheque_no"},
	"expense":          {"Expense", "expenses", "reference"},
	"deposit":          {"Deposit", "deposits", "deposit_no"},
	"invoice":          {"Invoice", "invoices", "invoice_no"},
	"customer_receipt": {"Receipt", "customer_receipts", "receipt_no"},
	"credit_memo":      {"Credit Memo", "credit_memos", "credit_memo_no"},
}

func VendorActivity(ctx context.Context, app core.App, tenant *access.AuthorizedTenant, p Parameters) ([]Table, error) {
	filter := p
	filter.Contact = 0
	lines, err := journalLines(ctx, app, tenant.Company.Id, filter)
	if err != nil {
		return nil, err
	}
	type vendorEntry struct{ contact, entry int64 }
	allLines := make(map[int64][]postedLine)
	vendorLines := make(map[vendorEntry][]postedLine)
	var keys []vendorEntry
	for _, line := range lines {
		if line.VoidReversal {
			continue
		}
		allLines[line.EntryID] = append(allLines[line.EntryID], line)
		if line.Contact == 0 || p.Contact == 0 && !line.Vendor || p.Contact != 0 && p.Contact != line.Contact {
			continue
		}
		key := vendorEntry{line.Contact, line.EntryID}
		if len(vendorLines[key]) == 0 {
			keys = append(keys, key)
		}
		vendorLines[key] = append(vendorLines[key], line)
	}
	slices.SortStableFunc(keys, func(a, b vendorEntry) int {
		first, second := vendorLines[a][0], vendorLines[b][0]
		if order := cmp.Compare(first.ContactName, second.ContactName); order != 0 {
			return order
		}
		if order := cmp.Compare(a.contact, b.contact); order != 0 {
			return order
		}
		if order := cmp.Compare(first.Date, second.Date); order != 0 {
			return order
		}
		return cmp.Compare(first.Number, second.Number)
	})
	table := newTable("activity", Column{"vendor", "Vendor", Text}, Column{"date", "Date", Date}, Column{"type", "Type", Text},
		Column{"doc_no", "Document", Text}, Column{"memo", "Memo", Text}, Column{"account", "Account", Text},
		Column{"split", "Split", List}, Column{"amount", "Amount", Cents}, Column{"is_void", "Void", Boolean})
	pageStart, pageEnd := pageBounds(len(keys), p)
	for _, key := range keys[pageStart:pageEnd] {
		lines := vendorLines[key]
		first := lines[0]
		debit, credit, err := debitCredit(lines)
		if err != nil {
			return nil, err
		}
		label, number, memo, err := vendorDocument(app, tenant.Company.Id, first)
		if err != nil {
			return nil, err
		}
		account, split, err := vendorSplit(allLines[key.entry], key.contact)
		if err != nil {
			return nil, err
		}
		table.Rows = append(table.Rows, Row{Values: map[string]any{
			"contact_id": key.contact, "entry_id": key.entry, "vendor": first.ContactName, "date": first.Date,
			"type": label, "doc_no": number, "memo": memo, "account": account, "split": split,
			"amount": max(debit, credit), "is_void": first.Void,
		}, Drills: map[string]Drill{"doc_no": first.drill(tenant.Company.GetString("slug"))}})
	}
	table.Totals = map[string]any{"count": len(keys)}
	return []Table{table}, nil
}

func vendorDocument(app core.App, company string, line postedLine) (string, string, string, error) {
	label, number, memo := "Journal entry", line.Number, line.EntryMemo
	source, ok := vendorDocuments[line.Source]
	if !ok {
		return label, number, memo, nil
	}
	label = source.label
	if line.SourceID == 0 {
		return label, number, memo, nil
	}
	doc, err := app.FindFirstRecordByFilter(source.table, "company = {:company} && public_id = {:id}", dbx.Params{"company": company, "id": line.SourceID})
	if errors.Is(err, sql.ErrNoRows) {
		return label, number, memo, nil
	}
	if err != nil {
		return "", "", "", err
	}
	if value := doc.GetString(source.number); value != "" {
		number = value
	}
	if value := doc.GetString("memo"); value != "" {
		memo = value
	}
	return label, number, memo, nil
}

func vendorSplit(lines []postedLine, contact int64) (string, []string, error) {
	relevant := make([]postedLine, 0, len(lines))
	for _, line := range lines {
		if line.Contact == 0 || line.Contact == contact {
			relevant = append(relevant, line)
		}
	}
	slices.SortStableFunc(relevant, func(a, b postedLine) int { return cmp.Compare(a.Order, b.Order) })
	main := relevant[0]
	for _, line := range relevant[1:] {
		size, mainSize := max(line.Debit, line.Credit), max(main.Debit, main.Credit)
		if size > mainSize || size == mainSize && line.Credit > 0 && main.Credit == 0 {
			main = line
		}
	}
	amounts := make(map[int64]ledger.Cents)
	labels := make(map[int64]string)
	var accounts []int64
	for _, line := range relevant {
		if line.Account == main.Account || main.Credit > 0 && line.Debit == 0 || main.Credit == 0 && line.Credit == 0 {
			continue
		}
		if _, ok := labels[line.Account]; !ok {
			labels[line.Account] = accountLabel(line)
			accounts = append(accounts, line.Account)
		}
		amount, err := amounts[line.Account].Add(line.Debit + line.Credit)
		if err != nil {
			return "", nil, err
		}
		amounts[line.Account] = amount
	}
	slices.SortStableFunc(accounts, func(a, b int64) int { return cmp.Compare(amounts[b], amounts[a]) })
	split := make([]string, 0, len(accounts))
	for _, account := range accounts {
		split = append(split, labels[account])
	}
	return accountLabel(main), split, nil
}
