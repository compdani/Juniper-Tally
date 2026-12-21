package ledger_test

import (
	"context"
	"testing"

	"github.com/compdani/lineledger/internal/ledger"
)

// A rejected transaction (unbalanced, or with a missing account) must not move
// the preview's AR/AP control totals.
func TestQuickBooksReplayControlTotalsIgnoreRejectedTransactions(t *testing.T) {
	env := newAccountEnv(t)
	svc := ledger.NewService(env.app, env.access)
	env.insertAccount(t, env.company, 9101, "1200", "Accounts Receivable", "asset", "accounts_receivable", "debit", false)
	env.insertAccount(t, env.company, 9102, "2000", "Accounts Payable", "liability", "accounts_payable", "credit", false)
	env.insertAccount(t, env.company, 9103, "4000", "Sales", "income", "income", "credit", false)

	iif := "!TRNS\tTRNSID\tTRNSTYPE\tDATE\tACCNT\tNAME\tAMOUNT\tDOCNUM\n" +
		"!SPL\tSPLID\tTRNSTYPE\tDATE\tACCNT\tNAME\tAMOUNT\n" +
		"!ENDTRNS\n" +
		// Balanced: AR +100.00.
		"TRNS\t1\tINVOICE\t01/05/2026\tAccounts Receivable\tAcme\t100.00\t1\n" +
		"SPL\t2\tINVOICE\t01/05/2026\tSales\tAcme\t-100.00\n" +
		"ENDTRNS\n" +
		// Unbalanced: must not add 500.00 AR.
		"TRNS\t3\tINVOICE\t01/06/2026\tAccounts Receivable\tAcme\t500.00\t2\n" +
		"SPL\t4\tINVOICE\t01/06/2026\tSales\tAcme\t-400.00\n" +
		"ENDTRNS\n" +
		// Missing account: must not add 70.00 AP.
		"TRNS\t5\tBILL\t01/07/2026\tAccounts Payable\tVendor\t-70.00\t3\n" +
		"SPL\t6\tBILL\t01/07/2026\tNo Such Account\tVendor\t70.00\n" +
		"ENDTRNS\n"

	res, err := svc.PreviewQuickBooksReplay(context.Background(), env.actor, env.company.Id,
		[]ledger.QuickBooksReplaySource{iifSource([]byte(iif))}, ledger.QuickBooksReplayOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Summary.ARBalanceCents != 10000 || res.Summary.APBalanceCents != 0 {
		t.Fatalf("control totals AR=%d AP=%d, want 10000 / 0 (summary %+v)", res.Summary.ARBalanceCents, res.Summary.APBalanceCents, res.Summary)
	}
	if res.Summary.Unbalanced != 1 {
		t.Fatalf("unbalanced = %d, want 1", res.Summary.Unbalanced)
	}
}
