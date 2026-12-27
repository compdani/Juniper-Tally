package ledger_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/ledger"
)

const undoTestCSV = "Date,Description,Amount\n" +
	"2026-06-05,ALREADY BOOKED,-75.00\n" +
	"2026-06-10,BANK FEE,-45.00\n" +
	"2026-06-11,VENDOR PURCHASE,-30.00\n" +
	"2026-06-12,BILL PAYMENT,-250.00\n" +
	"2026-06-13,MOVE TO SAVINGS,-500.00\n"

func undoTestAccounts(t *testing.T, env *accountEnv) {
	t.Helper()
	insertBankRecTestAccount(t, env, env.company, 8601, "1000", "Checking", "asset", "bank", "debit", "")
	insertBankRecTestAccount(t, env, env.company, 8602, "1010", "Savings", "asset", "bank", "debit", "")
	insertBankRecTestAccount(t, env, env.company, 8603, "6010", "Fees", "expense", "expense", "debit", "")
	insertSystemControlAccount(t, env.app, env.company, 8604, "2000", "Accounts Payable", "liability", "accounts_payable", "credit")
	insertMatchTestContact(t, env.app, env.company.Id, 8611, "Vendor Co", true, nil, nil)
}

func undoTestLine(t *testing.T, res ledger.BankStatementCommitResult, description string) ledger.BankStatementLineResult {
	t.Helper()
	for _, line := range res.Import.Lines {
		if line.Description == description {
			return line
		}
	}
	t.Fatalf("no statement line %q in %+v", description, res.Import.Lines)
	return ledger.BankStatementLineResult{}
}

func undoTestBalance(t *testing.T, app core.App, account int64) int64 {
	t.Helper()
	rec, err := app.FindFirstRecordByData(ledger.CollectionAccounts, "public_id", account)
	if err != nil {
		t.Fatal(err)
	}
	return rec.GetInt64("balance_cents")
}

// Undoing an import takes back everything it added, on the dates it was added,
// and leaves alone what was already in the books.
func TestUndoBankStatementImport(t *testing.T) {
	env := newAccountEnv(t)
	svc := ledger.NewService(env.app, env.access)
	ctx := context.Background()
	company := env.company.Id
	undoTestAccounts(t, env)
	_, booked := postManualEntryForBankRec(t, svc, env, env.company, "2026-06-05", 8603, 8601, 7500, "Already booked")
	bill := createAndPostBill(t, svc, env.actor, company, 8611, "vendor", 8603, "V-1", "2026-06-01", 25000)
	before := map[int64]int64{}
	for _, id := range []int64{8601, 8602, 8603, 8604} {
		before[id] = undoTestBalance(t, env.app, id)
	}

	committed := stageMatchAndCommitCSV(t, svc, env.actor, company, 8601, "checking.csv", undoTestCSV, true)
	savings := stageMatchAndCommitCSV(t, svc, env.actor, company, 8602, "savings.csv",
		"Date,Description,Amount\n2026-06-13,FROM CHECKING,500.00\n", true)
	if committed.MatchedCount != 1 {
		t.Fatalf("matched = %d, want the booked entry matched", committed.MatchedCount)
	}
	record := func(description string, input ledger.BankStatementLineRecordInput) ledger.BankStatementLineRecordResult {
		t.Helper()
		input.StatementLineID = undoTestLine(t, committed, description).ID
		res, err := svc.RecordBankStatementLine(ctx, env.actor, company, input)
		if err != nil {
			t.Fatalf("record %s: %v", description, err)
		}
		return res
	}
	fee := record("BANK FEE", ledger.BankStatementLineRecordInput{AccountID: 8603})
	expense := record("VENDOR PURCHASE", ledger.BankStatementLineRecordInput{AccountID: 8603, ContactID: int64Ptr(8611)})
	payment := record("BILL PAYMENT", ledger.BankStatementLineRecordInput{ContactID: int64Ptr(8611), BillID: int64Ptr(bill.ID)})
	if expense.ExpenseID == nil || payment.BillPaymentID == nil {
		t.Fatalf("records took the wrong path: %+v / %+v", expense, payment)
	}
	savingsLine := undoTestLine(t, savings, "FROM CHECKING").ID
	if _, err := svc.RecordBankStatementTransferPair(ctx, env.actor, company, undoTestLine(t, committed, "MOVE TO SAVINGS").ID, savingsLine); err != nil {
		t.Fatalf("record transfer: %v", err)
	}

	undo := func(confirm bool) (ledger.BankStatementUndoResult, error) {
		return svc.UndoBankStatementImport(ctx, env.actor, company, ledger.BankStatementUndoInput{ImportID: committed.Import.ID, ConfirmWarnings: confirm})
	}
	setCompany := func(field, value string) {
		t.Helper()
		rec, err := env.app.FindRecordById("companies", company)
		if err != nil {
			t.Fatal(err)
		}
		rec.Set(field, value)
		if err := env.app.Save(rec); err != nil {
			t.Fatal(err)
		}
	}
	setCompany("lock_date", "2026-06-10")
	if _, err := undo(true); !errors.Is(err, ledger.ErrPeriodLocked) {
		t.Fatalf("undo in a locked period: %v", err)
	}
	setCompany("lock_date", "")
	setCompany("warn_date", "2026-06-10")
	if _, err := undo(false); !errors.Is(err, ledger.ErrWarningConfirmation) {
		t.Fatalf("undo before the warning date: %v", err)
	}
	if undoTestBalance(t, env.app, 8601) == before[8601] {
		t.Fatal("a refused undo changed the books")
	}

	res, err := undo(true)
	if err != nil {
		t.Fatalf("undo: %v", err)
	}
	if res.VoidedCount != 4 || res.ReturnedToReview != 1 || !res.ReconciliationRemoved ||
		res.Import.Status != ledger.BankStatementImportStatusUndone || res.Import.MatchedCount != 0 || res.Import.CreatedCount != 0 {
		t.Fatalf("undo result = %+v", res)
	}
	for id, want := range before {
		if got := undoTestBalance(t, env.app, id); got != want {
			t.Errorf("account %d balance = %d, want %d", id, got, want)
		}
	}
	if rec := findBillRecordByPubID(t, env.app, company, bill.ID); rec.GetInt64("amount_paid_cents") != 0 || rec.GetString("status") == "paid" {
		t.Errorf("bill still paid: %s %d", rec.GetString("status"), rec.GetInt64("amount_paid_cents"))
	}
	original := findJournalLineRecord(t, env.app, company, fee.BankJournalLineID)
	reversal, err := env.app.FindFirstRecordByFilter(ledger.CollectionJournalEntries, "reverses_entry = {:entry}",
		dbx.Params{"entry": original.GetString("journal_entry")})
	if err != nil || reversal.GetString("entry_date") != "2026-06-10" {
		t.Errorf("fee reversal = %v, %v; want it dated 2026-06-10", reversal, err)
	}
	if line := findJournalLineRecord(t, env.app, company, booked[8601]); line.GetString("reconciliation") != "" {
		t.Error("the entry booked by hand was touched")
	}
	other, err := svc.GetBankStatementImport(ctx, env.actor, company, savings.Import.ID)
	if err != nil || other.Status != ledger.BankStatementImportStatusCommitted || other.CreatedCount != 0 ||
		other.Lines[0].MatchStatus != ledger.StatementLineMatchStatusUnmatched {
		t.Errorf("other side of the transfer = %+v, %v", other, err)
	}

	var undoErr *ledger.BankStatementUndoError
	if _, err := undo(true); !errors.As(err, &undoErr) || !strings.Contains(undoErr.Message, "already been undone") {
		t.Errorf("second undo: %v", err)
	}
	if _, err := svc.RecordBankStatementLine(ctx, env.actor, company, ledger.BankStatementLineRecordInput{
		StatementLineID: undoTestLine(t, committed, "BANK FEE").ID, AccountID: 8603,
	}); err == nil {
		t.Error("recorded a line of an undone import")
	}

	// The same file imports again, with nothing taken for a duplicate.
	again := stageMatchAndCommitCSV(t, svc, env.actor, company, 8601, "checking-again.csv", undoTestCSV, true)
	if again.DuplicateCount != 0 || again.MatchedCount != 1 {
		t.Errorf("re-import = %d duplicates, %d matched; want 0 and 1", again.DuplicateCount, again.MatchedCount)
	}
}

// A finished reconciliation has to be undone first, and one the user is still
// working on keeps their other ticks.
func TestUndoBankStatementImportRespectsReconciliations(t *testing.T) {
	env := newAccountEnv(t)
	svc := ledger.NewService(env.app, env.access)
	ctx := context.Background()
	company := env.company.Id
	undoTestAccounts(t, env)
	_, mine := postManualEntryForBankRec(t, svc, env, env.company, "2026-06-03", 8603, 8601, 1100, "Ticked by hand")
	committed := stageMatchAndCommitCSV(t, svc, env.actor, company, 8601, "fees.csv",
		"Date,Description,Amount\n2026-06-10,BANK FEE,-45.00\n", true)
	fee, err := svc.RecordBankStatementLine(ctx, env.actor, company, ledger.BankStatementLineRecordInput{
		StatementLineID: committed.Import.Lines[0].ID, AccountID: 8603,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := env.app.FindFirstRecordByData(ledger.CollectionBankReconciliations, "public_id", committed.Reconciliation.ID)
	if err != nil {
		t.Fatal(err)
	}
	rec.Set("marked_line_ids", []int64{mine[8601], fee.BankJournalLineID})
	rec.Set("status", ledger.BankReconciliationStatusCompleted)
	if err := env.app.Save(rec); err != nil {
		t.Fatal(err)
	}
	input := ledger.BankStatementUndoInput{ImportID: committed.Import.ID, ConfirmWarnings: true}
	var undoErr *ledger.BankStatementUndoError
	if _, err := svc.UndoBankStatementImport(ctx, env.actor, company, input); !errors.As(err, &undoErr) || !strings.Contains(undoErr.Message, "reconciliation is finished") {
		t.Fatalf("undo under a finished reconciliation: %v", err)
	}
	rec.Set("status", ledger.BankReconciliationStatusInProgress)
	if err := env.app.Save(rec); err != nil {
		t.Fatal(err)
	}
	res, err := svc.UndoBankStatementImport(ctx, env.actor, company, input)
	if err != nil || res.VoidedCount != 1 || res.ReconciliationRemoved {
		t.Fatalf("undo = %+v, %v", res, err)
	}
	if rec, err = env.app.FindRecordById(ledger.CollectionBankReconciliations, rec.Id); err != nil {
		t.Fatal(err)
	}
	var marked []int64
	if err := rec.UnmarshalJSONField("marked_line_ids", &marked); err != nil || !slices.Equal(marked, []int64{mine[8601]}) {
		t.Fatalf("ticks left = %v, %v; want only the hand-ticked line", marked, err)
	}
}
