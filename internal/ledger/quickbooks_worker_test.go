package ledger_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/filesystem"
	"github.com/compdani/lineledger/internal/audit"
	"github.com/compdani/lineledger/internal/ledger"
)

// phpPutCSV formats one CSV record identically to PHP's fputcsv() default
// rules (quoting any field containing whitespace, comma, or quote).
func phpPutCSV(buf *bytes.Buffer, fields []string) {
	for i, f := range fields {
		if i > 0 {
			buf.WriteByte(',')
		}
		if strings.ContainsAny(f, " \t\n\r,\"") {
			buf.WriteByte('"')
			buf.WriteString(strings.ReplaceAll(f, `"`, `""`))
			buf.WriteByte('"')
		} else {
			buf.WriteString(f)
		}
	}
	buf.WriteByte('\n')
}

// buildLargeQuickBooksCSV reproduces ScenarioRunner::buildLargeQuickBooksCsv
// from migration/oracles/src/ScenarioRunner.php byte-for-byte.
func buildLargeQuickBooksCSV() (journalCSV, accountListingCSV []byte) {
	accounts := []struct {
		label string
		typ   string
	}{
		{"9101 · Operating Bank", "Bank"},
		{"9102 · Trade Receivable Control", "Accounts Receivable"},
		{"9103 · Sales Tax Payable", "Other Current Liability"},
		{"9104 · Opening Equity", "Equity"},
		{"9105 · Service Revenue", "Income"},
		{"9106 · Subcontract Expense", "Expense"},
		{"9107 · Rent Expense", "Expense"},
		{"9108 · Payroll Expense", "Expense"},
		{"9109 · Software Expense", "Expense"},
		{"9110 · Travel Expense", "Expense"},
	}

	var chartBuf bytes.Buffer
	phpPutCSV(&chartBuf, []string{"Account", "Type", "Accnt. #"})
	for _, a := range accounts {
		code := strings.SplitN(a.label, " ", 2)[0]
		phpPutCSV(&chartBuf, []string{a.label, a.typ, code})
	}

	var journalBuf bytes.Buffer
	phpPutCSV(&journalBuf, []string{"Trans #", "Type", "Date", "Num", "Name", "Memo", "Account", "Debit", "Credit"})

	type line struct {
		account string
		debit   int64
		credit  int64
	}
	formatCents := func(c int64) string {
		if c == 0 {
			return ""
		}
		return fmt.Sprintf("%d.%02d", c/100, c%100)
	}
	writeTxn := func(trans, typ, date, num, name string, lines []line) {
		for i, ln := range lines {
			tVal, typVal, dateVal, numVal := "", "", "", ""
			if i == 0 {
				tVal, typVal, dateVal, numVal = trans, typ, date, num
			}
			phpPutCSV(&journalBuf, []string{
				tVal, typVal, dateVal, numVal, name, "", ln.account,
				formatCents(ln.debit), formatCents(ln.credit),
			})
		}
	}

	writeTxn("L-000000", "Deposit", "2023-01-02", "", "Synthetic Opening", []line{
		{"9101 · Operating Bank", 10_000_000, 0},
		{"9104 · Opening Equity", 0, 10_000_000},
	})

	for i := 1; i <= 2000; i++ {
		year := 2023 + (i % 3)
		month := ((i - 1) % 12) + 1
		day := ((i - 1) % 27) + 2
		date := fmt.Sprintf("%04d-%02d-%02d", year, month, day)
		base := int64(10_000 + ((i * 137) % 90_000))
		txn := i % 5
		amount := base
		if txn <= 1 {
			amount = base * 4
		}
		trans := fmt.Sprintf("L-%06d", i)

		switch txn {
		case 0:
			tax := amount / 20
			writeTxn(trans, "Invoice", date, fmt.Sprintf("INV-%d", i), "Synthetic Customer", []line{
				{"9102 · Trade Receivable Control", amount, 0},
				{"9105 · Service Revenue", 0, amount - tax},
				{"9103 · Sales Tax Payable", 0, tax},
			})
		case 1:
			writeTxn(trans, "Payment", date, "", "Synthetic Customer", []line{
				{"9101 · Operating Bank", amount, 0},
				{"9102 · Trade Receivable Control", 0, amount},
			})
		case 2:
			exp := "9107 · Rent Expense"
			if i%2 == 0 {
				exp = "9106 · Subcontract Expense"
			}
			writeTxn(trans, "Bill", date, fmt.Sprintf("BILL-%d", i), "Synthetic Vendor", []line{
				{exp, amount, 0},
				{"9101 · Operating Bank", 0, amount},
			})
		case 3:
			writeTxn(trans, "Cheque", date, fmt.Sprintf("CHQ-%d", i), "Synthetic Payroll", []line{
				{"9108 · Payroll Expense", amount, 0},
				{"9101 · Operating Bank", 0, amount},
			})
		default:
			exp := "9110 · Travel Expense"
			if i%2 == 0 {
				exp = "9109 · Software Expense"
			}
			writeTxn(trans, "Journal", date, fmt.Sprintf("JE-%d", i), "Synthetic Operations", []line{
				{exp, amount, 0},
				{"9101 · Operating Bank", 0, amount},
			})
		}
	}

	return journalBuf.Bytes(), chartBuf.Bytes()
}

func stageUploadRecord(t *testing.T, app core.App, companyID, runID, step, filename string, data []byte) *core.Record {
	t.Helper()
	col, err := app.FindCollectionByNameOrId(ledger.CollectionQuickBooksUploads)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	pbFile, err := filesystem.NewFileFromBytes(data, filename)
	if err != nil {
		t.Fatal(err)
	}
	rec := core.NewRecord(col)
	rec.Set("company", companyID)
	rec.Set("run", runID)
	rec.Set("step", step)
	rec.Set("filename", filename)
	rec.Set("sha256", hex.EncodeToString(sum[:]))
	rec.Set("size_bytes", int64(len(data)))
	rec.Set("file", pbFile)
	if err := app.Save(rec); err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestQuickBooksLargeImport2001TransactionsMatchesGoldenOracle(t *testing.T) {
	journalCSV, chartCSV := buildLargeQuickBooksCSV()

	goldenPath := filepath.Join("..", "..", "migration", "oracles", "golden", "quickbooks-large-import.json")
	goldenBytes, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden snapshot: %v", err)
	}
	var golden struct {
		Evidence struct {
			GeneratedFixture struct {
				AccountListingSHA256 string `json:"account_listing_sha256"`
				JournalCSVBytes      int    `json:"journal_csv_bytes"`
				JournalCSVSHA256     string `json:"journal_csv_sha256"`
				Transactions         int    `json:"transactions"`
			} `json:"generated_fixture"`
			Import struct {
				Summary ledger.QuickBooksReplaySummary `json:"summary"`
			} `json:"import"`
			JournalTotals struct {
				Entries     int   `json:"entries"`
				Lines       int   `json:"lines"`
				DebitCents  int64 `json:"debit_cents"`
				CreditCents int64 `json:"credit_cents"`
			} `json:"journal_totals"`
			Accounts []struct {
				Code               string `json:"code"`
				StoredBalanceCents int64  `json:"stored_balance_cents"`
			} `json:"accounts"`
			TrialBalance struct {
				AsOf string `json:"as_of"`
				Rows []struct {
					AccountCode   string `json:"account_code"`
					BalanceCents  int64  `json:"balance_cents"`
					NormalBalance string `json:"normal_balance"`
				} `json:"rows"`
			} `json:"trial_balance"`
		} `json:"evidence"`
	}
	if err := json.Unmarshal(goldenBytes, &golden); err != nil {
		t.Fatalf("unmarshal golden: %v", err)
	}

	// Prove the generated fixture is byte-for-byte identical to the Laravel oracle input.
	gotChartSum := sha256.Sum256(chartCSV)
	gotJournalSum := sha256.Sum256(journalCSV)
	if hex.EncodeToString(gotChartSum[:]) != golden.Evidence.GeneratedFixture.AccountListingSHA256 {
		t.Fatalf("account listing sha256 = %x, want %s", gotChartSum, golden.Evidence.GeneratedFixture.AccountListingSHA256)
	}
	if len(journalCSV) != golden.Evidence.GeneratedFixture.JournalCSVBytes ||
		hex.EncodeToString(gotJournalSum[:]) != golden.Evidence.GeneratedFixture.JournalCSVSHA256 {
		t.Fatalf("journal csv bytes=%d sha256=%x, want bytes=%d sha256=%s",
			len(journalCSV), gotJournalSum, golden.Evidence.GeneratedFixture.JournalCSVBytes, golden.Evidence.GeneratedFixture.JournalCSVSHA256)
	}

	env := newAccountEnv(t)
	svc := ledger.NewService(env.app, env.access)
	ctx := context.Background()

	// Seed Retained Earnings (3900) so FiscalTrialBalance rolls prior-year net income into 3900 just like Laravel.
	env.insertAccount(t, env.company, 9300, "3900", "Retained Earnings", "equity", "retained_earnings", "credit", true)

	run, err := svc.StartOrResumeQuickBooksMigration(ctx, env.actor, env.company.Id, ledger.QuickBooksModeFullHistory, "")
	if err != nil {
		t.Fatalf("start run: %v", err)
	}

	journalUpload := stageUploadRecord(t, env.app, env.company.Id, run.ID, "general_ledger", "large-journal.csv", journalCSV)
	chartUpload := stageUploadRecord(t, env.app, env.company.Id, run.ID, "general_ledger", "large-accounts.csv", chartCSV)

	job, err := svc.EnqueueQuickBooksReplayJob(ctx, env.actor, env.company.Id, ledger.QuickBooksReplayJobPayload{
		UploadIDs:            []string{journalUpload.Id},
		AccountTypesUploadID: chartUpload.Id,
		SourceFormat:         "csv",
		AutoCreateAccounts:   true,
		LinkContactNames:     false,
		ReconstructDocuments: false,
	})
	if err != nil {
		t.Fatalf("enqueue job: %v", err)
	}
	if job.Status != ledger.JobStatusQueued {
		t.Fatalf("enqueued job status = %q, want queued", job.Status)
	}

	done, err := svc.RunQuickBooksReplayJob(ctx, env.actor, env.company.Id, job.ID, "test-worker")
	if err != nil {
		t.Fatalf("run job: %v", err)
	}
	if done.Status != ledger.JobStatusCompleted || done.ProgressDone != 2001 || done.ProgressTotal != 2001 {
		t.Fatalf("completed job = %+v", done)
	}

	var replayRes ledger.QuickBooksReplayResult
	if err := json.Unmarshal(done.Result, &replayRes); err != nil {
		t.Fatalf("unmarshal job result: %v", err)
	}
	wantSummary := golden.Evidence.Import.Summary
	if !replayRes.OK() ||
		replayRes.Summary.Transactions != wantSummary.Transactions ||
		replayRes.Summary.Committed != wantSummary.Committed ||
		replayRes.Summary.Lines != wantSummary.Lines ||
		replayRes.Summary.ARBalanceCents != wantSummary.ARBalanceCents ||
		replayRes.Summary.APBalanceCents != wantSummary.APBalanceCents {
		t.Fatalf("replay summary = %+v, want %+v", replayRes.Summary, wantSummary)
	}

	// Verify journal totals in DB.
	var totals struct {
		Entries int   `db:"entries"`
		Lines   int   `db:"lines"`
		Debit   int64 `db:"debit"`
		Credit  int64 `db:"credit"`
	}
	if err := env.app.DB().NewQuery(`
		SELECT
			(SELECT COUNT(*) FROM journal_entries WHERE company = {:company}) AS entries,
			COUNT(*) AS lines,
			COALESCE(SUM(debit_cents), 0) AS debit,
			COALESCE(SUM(credit_cents), 0) AS credit
		FROM journal_lines
		WHERE company = {:company}
	`).Bind(dbx.Params{"company": env.company.Id}).One(&totals); err != nil {
		t.Fatal(err)
	}
	if totals.Entries != golden.Evidence.JournalTotals.Entries ||
		totals.Lines != golden.Evidence.JournalTotals.Lines ||
		totals.Debit != golden.Evidence.JournalTotals.DebitCents ||
		totals.Credit != golden.Evidence.JournalTotals.CreditCents {
		t.Fatalf("journal totals = %+v, want %+v", totals, golden.Evidence.JournalTotals)
	}

	// Verify every non-zero account balance matches the golden snapshot to the cent.
	for _, wantAcc := range golden.Evidence.Accounts {
		if wantAcc.StoredBalanceCents == 0 {
			continue
		}
		acc := accountByCode(t, env.app, env.company.Id, wantAcc.Code)
		if got := int64(acc.GetFloat("balance_cents")); got != wantAcc.StoredBalanceCents {
			t.Fatalf("account %s balance_cents = %d, want %d", wantAcc.Code, got, wantAcc.StoredBalanceCents)
		}
	}

	// Verify FiscalTrialBalance as of 2025-12-31 matches golden trial balance rows to the cent.
	tb, err := svc.FiscalTrialBalance(ctx, env.actor, env.company.Id, golden.Evidence.TrialBalance.AsOf)
	if err != nil {
		t.Fatalf("fiscal trial balance: %v", err)
	}
	if tb.TotalDebitCents != tb.TotalCreditCents {
		t.Fatalf("trial balance unbalanced: debit=%d credit=%d", tb.TotalDebitCents, tb.TotalCreditCents)
	}
	gotByCode := make(map[string]int64, len(tb.Accounts))
	for _, row := range tb.Accounts {
		if row.DebitCents > 0 {
			gotByCode[row.Code] = int64(row.DebitCents)
		} else {
			gotByCode[row.Code] = int64(row.CreditCents)
		}
	}
	if len(gotByCode) != len(golden.Evidence.TrialBalance.Rows) {
		t.Fatalf("trial balance row count = %d, want %d", len(gotByCode), len(golden.Evidence.TrialBalance.Rows))
	}
	for _, wantRow := range golden.Evidence.TrialBalance.Rows {
		if got := gotByCode[wantRow.AccountCode]; got != wantRow.BalanceCents {
			t.Fatalf("trial balance %s = %d, want %d", wantRow.AccountCode, got, wantRow.BalanceCents)
		}
	}

	integrity, err := ledger.CheckIntegrity(ctx, env.app, env.company.Id)
	if err != nil || !integrity.OK || integrity.CheckedEntries != 2001 {
		t.Fatalf("integrity = %+v, err=%v", integrity, err)
	}
	auditRep, err := audit.Verify(env.app, env.company.Id)
	if err != nil || !auditRep.OK {
		t.Fatalf("audit = %+v, err=%v", auditRep, err)
	}
}

func TestQuickBooksReplayWorkerFencingOnRollback(t *testing.T) {
	env := newAccountEnv(t)
	svc := ledger.NewService(env.app, env.access)
	ctx := context.Background()

	run, err := svc.StartOrResumeQuickBooksMigration(ctx, env.actor, env.company.Id, ledger.QuickBooksModeFullHistory, "")
	if err != nil {
		t.Fatalf("start run: %v", err)
	}

	sampleCSV := []byte("Trans #,Type,Date,Num,Name,Memo,Account,Debit,Credit\n" +
		"1,Deposit,2024-01-05,DEP-1,Ada,,1000 · Chequing,100.00,\n" +
		",,,,,,4000 · Sales,,100.00\n")
	upload := stageUploadRecord(t, env.app, env.company.Id, run.ID, "general_ledger", "sample.csv", sampleCSV)

	job, err := svc.EnqueueQuickBooksReplayJob(ctx, env.actor, env.company.Id, ledger.QuickBooksReplayJobPayload{
		UploadIDs:          []string{upload.Id},
		SourceFormat:       "csv",
		AutoCreateAccounts: true,
	})
	if err != nil {
		t.Fatalf("enqueue job: %v", err)
	}

	// Rollback advances fencing_token and cancels queued/running jobs immediately.
	if _, err := svc.RollbackQuickBooksFullHistory(ctx, env.actor, env.company.Id); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	after, err := svc.GetQuickBooksJob(ctx, env.actor, env.company.Id, job.ID)
	if err != nil {
		t.Fatalf("get job after rollback: %v", err)
	}
	if after.Status != ledger.JobStatusCanceled {
		t.Fatalf("job status after rollback = %q, want canceled", after.Status)
	}

	// Attempting to run the canceled/fenced job is a safe no-op and posts 0 entries.
	ran, err := svc.RunQuickBooksReplayJob(ctx, env.actor, env.company.Id, job.ID, "stale-worker")
	if err != nil || ran.Status != ledger.JobStatusCanceled {
		t.Fatalf("run canceled job = %+v, err=%v", ran, err)
	}
	if n := countTableRows(t, env.app, ledger.CollectionJournalEntries, env.company.Id); n != 0 {
		t.Fatalf("fenced worker posted %d entries, want 0", n)
	}

	// Direct CheckFence test: a mid-flight fence rejection aborts replay immediately.
	_, err = svc.CommitQuickBooksReplay(ctx, env.actor, env.company.Id, []ledger.QuickBooksReplaySource{
		journalCSVSource(sampleCSV),
	}, ledger.QuickBooksReplayOptions{
		AutoCreateAccounts: true,
		CheckFence: func(core.App) error {
			return ledger.ErrJobFenced
		},
	})
	if !errors.Is(err, ledger.ErrJobFenced) {
		t.Fatalf("expected ErrJobFenced, got %v", err)
	}
	if n := countTableRows(t, env.app, ledger.CollectionJournalEntries, env.company.Id); n != 0 {
		t.Fatalf("mid-flight fenced replay posted %d entries, want 0", n)
	}
}
