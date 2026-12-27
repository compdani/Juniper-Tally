package ledger_test

import (
	"context"
	"errors"
	"testing"

	"github.com/compdani/lineledger/internal/ledger"
)

// A deposit can pay customer invoices straight from the statement, the way an
// outflow pays bills, and undoing the import opens the invoices again.
func TestBankStatementDepositPaysInvoices(t *testing.T) {
	env := newAccountEnv(t)
	svc := ledger.NewService(env.app, env.access)
	ctx := context.Background()
	company := env.company.Id
	insertBankRecTestAccount(t, env, env.company, 8701, "1000", "Checking", "asset", "bank", "debit", "")
	insertBankRecTestAccount(t, env, env.company, 8702, "4000", "Sales", "income", "income", "credit", "")
	insertSystemControlAccount(t, env.app, env.company, 8703, "1100", "Accounts Receivable", "asset", "accounts_receivable", "debit")
	for id, name := range map[int64]string{8711: "Acme", 8712: "Other Customer"} {
		contact := insertMatchTestContact(t, env.app, company, id, name, true, nil, nil)
		contact.Set("is_vendor", false)
		contact.Set("is_customer", true)
		if err := env.app.Save(contact); err != nil {
			t.Fatal(err)
		}
	}
	insertMatchTestContact(t, env.app, company, 8713, "Vendor Only", true, nil, nil)
	invoice := func(contact int64, no, due string, cents ledger.Cents) int64 {
		t.Helper()
		draft := must[ledger.InvoiceResult](t)(svc.SaveInvoice(ctx, env.actor, company, ledger.InvoiceInput{
			ContactID: contact, InvoiceNo: no, InvoiceDate: "2026-06-01", DueDate: due,
			Lines: []ledger.DocumentLineInput{documentLine(8702, "1", cents)},
		}))
		must[ledger.InvoiceResult](t)(svc.PostInvoice(ctx, env.actor, company, draft.ID))
		return draft.ID
	}
	second := invoice(8711, "INV-2", "2026-06-20", 40000)
	first := invoice(8711, "INV-1", "2026-06-10", 10000)
	theirs := invoice(8712, "INV-3", "2026-06-10", 30000)

	committed := stageMatchAndCommitCSV(t, svc, env.actor, company, 8701, "deposits.csv",
		"Date,Description,Amount\n2026-06-15,ACME DEPOSIT,300.00\n2026-06-16,OUT,-100.00\n", true)
	deposit, out := committed.Import.Lines[0].ID, committed.Import.Lines[1].ID

	open := must[[]ledger.BankStatementOpenInvoiceResult](t)(svc.ListBankStatementLineOpenInvoices(ctx, env.actor, company, deposit, 8711))
	if len(open) != 2 || open[0].ID != first || open[0].OpenBalanceCents != 10000 || open[1].InvoiceNo != "INV-2" {
		t.Fatalf("open invoices = %+v", open)
	}
	if none := must[[]ledger.BankStatementOpenInvoiceResult](t)(svc.ListBankStatementLineOpenInvoices(ctx, env.actor, company, deposit, 8713)); len(none) != 0 {
		t.Errorf("a vendor was offered invoices: %+v", none)
	}
	if _, err := svc.ListBankStatementLineOpenInvoices(ctx, env.actor, company, out, 8711); !errors.Is(err, ledger.ErrInvalidBankStatementImport) {
		t.Errorf("open invoices for money going out: %v", err)
	}

	type allocs = []ledger.BankStatementInvoiceAllocation
	record := func(line, contact int64, a allocs) (ledger.BankStatementLineRecordResult, error) {
		return svc.RecordBankStatementLine(ctx, env.actor, company, ledger.BankStatementLineRecordInput{
			StatementLineID: line, ContactID: int64Ptr(contact), InvoiceAllocations: a, IdempotencyKey: "deposit-1",
		})
	}
	for name, test := range map[string]struct {
		line, contact int64
		allocs        allocs
		want          error
	}{
		"money going out":     {out, 8711, allocs{{InvoiceID: first, AmountCents: 10000}}, ledger.ErrInvalidBankStatementImport},
		"not a customer":      {deposit, 8713, allocs{{InvoiceID: second, AmountCents: 30000}}, ledger.ErrInvalidBankStatementImport},
		"another's invoice":   {deposit, 8711, allocs{{InvoiceID: theirs, AmountCents: 30000}}, ledger.ErrInvalidBankStatementImport},
		"short of the amount": {deposit, 8711, allocs{{InvoiceID: first, AmountCents: 10000}}, ledger.ErrInvalidBankStatementImport},
		"over the balance":    {deposit, 8711, allocs{{InvoiceID: first, AmountCents: 30000}}, ledger.ErrBankStatementImportConflict},
	} {
		if _, err := record(test.line, test.contact, test.allocs); !errors.Is(err, test.want) {
			t.Errorf("%s: %v, want %v", name, err, test.want)
		}
	}
	if got := undoTestBalance(t, env.app, 8701); got != 0 {
		t.Fatalf("a refused deposit posted %d", got)
	}

	split := allocs{{InvoiceID: first, AmountCents: 10000}, {InvoiceID: second, AmountCents: 20000}}
	result, err := record(deposit, 8711, split)
	if err != nil {
		t.Fatal(err)
	}
	if result.CustomerReceiptID == nil || result.CustomerReceiptNo == "" || result.HomeAmountCents != 30000 ||
		result.Line.MatchStatus != ledger.StatementLineMatchStatusCreated || result.Line.MatchedJournalLineID == nil ||
		*result.Line.MatchedJournalLineID != result.BankJournalLineID {
		t.Fatalf("result = %+v", result)
	}
	if replay, err := record(deposit, 8711, split); err != nil || !replay.Replayed || *replay.CustomerReceiptID != *result.CustomerReceiptID {
		t.Fatalf("replay = %+v, %v", replay, err)
	}
	checkInvoice := func(id int64, status string, paid int64) {
		t.Helper()
		got, err := env.app.FindFirstRecordByData(ledger.CollectionInvoices, "public_id", id)
		if err != nil {
			t.Fatal(err)
		}
		if got.GetString("status") != status || got.GetInt64("amount_paid_cents") != paid {
			t.Errorf("invoice %s = %s paid %d, want %s paid %d", got.GetString("invoice_no"), got.GetString("status"), got.GetInt64("amount_paid_cents"), status, paid)
		}
	}
	checkInvoice(first, "paid", 10000)
	checkInvoice(second, "partial", 20000)
	if bank, ar := undoTestBalance(t, env.app, 8701), undoTestBalance(t, env.app, 8703); bank != 30000 || ar != 50000 {
		t.Errorf("bank = %d, receivable = %d; want 30000 and 50000", bank, ar)
	}

	undone, err := svc.UndoBankStatementImport(ctx, env.actor, company, ledger.BankStatementUndoInput{ImportID: committed.Import.ID})
	if err != nil || undone.VoidedCount != 1 {
		t.Fatalf("undo = %+v, %v", undone, err)
	}
	checkInvoice(first, "posted", 0)
	checkInvoice(second, "posted", 0)
	if bank, ar := undoTestBalance(t, env.app, 8701), undoTestBalance(t, env.app, 8703); bank != 0 || ar != 80000 {
		t.Errorf("after undo bank = %d, receivable = %d; want 0 and 80000", bank, ar)
	}
}
