package ledger_test

import (
	"context"
	"errors"
	"testing"

	"github.com/compdani/lineledger/internal/ledger"
)

// A possible match has to be settled first: confirming posts nothing, and no
// other action may record the same transaction twice.
func TestReviewPossibleMatchIsConfirmedNotRecordedTwice(t *testing.T) {
	env := newAccountEnv(t)
	svc := ledger.NewService(env.app, env.access)
	ctx := context.Background()
	company := env.company.Id
	insertBankRecTestAccount(t, env, env.company, 8101, "1000", "Bank", "asset", "bank", "debit", "")
	insertBankRecTestAccount(t, env, env.company, 8102, "1010", "Savings", "asset", "bank", "debit", "")
	insertBankRecTestAccount(t, env, env.company, 8103, "6010", "Hosting", "expense", "expense", "debit", "")
	_, near := postManualEntryForBankRec(t, svc, env, env.company, "2026-06-28", 8103, 8101, 7500, "Hosting June")
	_, far := postManualEntryForBankRec(t, svc, env, env.company, "2026-08-20", 8103, 8101, 7500, "Hosting August")

	commit := stageMatchAndCommitCSV(t, svc, env.actor, company, 8101, "jun.csv", "Date,Description,Amount\n2026-06-05,HOSTING,-75.00\n", true)
	stageMatchAndCommitCSV(t, svc, env.actor, company, 8102, "sav.csv", "Date,Description,Amount\n2026-06-05,FROM BANK,75.00\n", true)
	line := commit.Import.Lines[0]
	if line.MatchStatus != ledger.StatementLineMatchStatusSuggested {
		t.Fatalf("line status = %q", line.MatchStatus)
	}
	review, err := svc.ListReviewBankStatementLines(ctx, env.actor, company, 0, false)
	if err != nil || len(review) != 2 {
		t.Fatalf("review = %+v, %v", review, err)
	}
	var savings int64
	for _, row := range review {
		if row.ID != line.ID {
			savings = row.ID
		} else if len(row.MatchCandidates) != 2 || row.MatchCandidates[0].JournalLineID != near[8101] {
			t.Fatalf("candidates = %+v", row.MatchCandidates)
		}
	}

	journals := countCompanyCollectionRecords(t, env.app, ledger.CollectionJournalEntries, company)
	_, recordErr := svc.RecordBankStatementLine(ctx, env.actor, company, ledger.BankStatementLineRecordInput{StatementLineID: line.ID, AccountID: 8103})
	_, splitErr := svc.SplitBankStatementLine(ctx, env.actor, company, ledger.BankStatementLineSplitInput{StatementLineID: line.ID,
		Splits: []ledger.BankStatementSplitLineInput{{AccountID: 8103, AmountCents: 5000}, {AccountID: 8103, AmountCents: 2500}}})
	_, excludeErr := svc.SetBankStatementLineExcluded(ctx, env.actor, company, line.ID, true)
	_, transferErr := svc.RecordBankStatementTransferPair(ctx, env.actor, company, line.ID, savings)
	for name, err := range map[string]error{"record": recordErr, "split": splitErr, "exclude": excludeErr, "transfer": transferErr} {
		if !errors.Is(err, ledger.ErrBankStatementPossibleMatch) {
			t.Errorf("%s = %v, want the possible-match refusal", name, err)
		}
	}
	if pairs, err := svc.SuggestBankStatementTransfers(ctx, env.actor, company); err != nil || len(pairs) != 0 {
		t.Errorf("transfer suggestions = %+v, %v", pairs, err)
	}

	matched, err := svc.ConfirmReviewStatementLineMatch(ctx, env.actor, company, line.ID, far[8101])
	if err != nil || matched.MatchStatus != ledger.StatementLineMatchStatusMatched || matched.MatchedJournalLineID == nil || *matched.MatchedJournalLineID != far[8101] {
		t.Fatalf("confirm = %+v, %v", matched, err)
	}
	if after := countCompanyCollectionRecords(t, env.app, ledger.CollectionJournalEntries, company); after != journals {
		t.Fatalf("confirming posted %d entries", after-journals)
	}
	if _, err := svc.ConfirmReviewStatementLineMatch(ctx, env.actor, company, line.ID, 0); !errors.Is(err, ledger.ErrBankStatementImportConflict) {
		t.Fatalf("second confirm = %v", err)
	}
}

// The suggested entry is still the same transaction after it was reconciled.
func TestReviewConfirmsAnEntryThatWasReconciledMeanwhile(t *testing.T) {
	env := newAccountEnv(t)
	svc := ledger.NewService(env.app, env.access)
	ctx := context.Background()
	company := env.company.Id
	insertBankRecTestAccount(t, env, env.company, 8101, "1000", "Bank", "asset", "bank", "debit", "")
	insertBankRecTestAccount(t, env, env.company, 8103, "6010", "Hosting", "expense", "expense", "debit", "")
	_, entry := postManualEntryForBankRec(t, svc, env, env.company, "2026-06-28", 8103, 8101, 7500, "Hosting June")
	commit := stageMatchAndCommitCSV(t, svc, env.actor, company, 8101, "jun.csv", "Date,Description,Amount\n2026-06-05,HOSTING,-75.00\n", true)
	rec, err := env.app.FindFirstRecordByData(ledger.CollectionJournalLines, "public_id", entry[8101])
	if err != nil {
		t.Fatal(err)
	}
	rec.Set("cleared_at", "2026-06-30 00:00:00.000Z")
	if err := env.app.Save(rec); err != nil {
		t.Fatal(err)
	}
	matched, err := svc.ConfirmReviewStatementLineMatch(ctx, env.actor, company, commit.Import.Lines[0].ID, 0)
	if err != nil || matched.MatchStatus != ledger.StatementLineMatchStatusMatched {
		t.Fatalf("confirm = %+v, %v", matched, err)
	}
}
