package ledger_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/compdani/lineledger/internal/ledger"
)

func TestGIFIExportNaturalAmountsAndRetainedEarnings(t *testing.T) {
	env := newJournalEnv(t)
	svc := ledger.NewService(env.app, env.access)
	ctx := context.Background()
	bank := env.createAccount(env.company, 8101, "1010", "Bank", "asset", "bank", "debit")
	revenue := env.createAccount(env.company, 8102, "4010", "Revenue", "income", "income", "credit")
	expense := env.createAccount(env.company, 8103, "6010", "Expense", "expense", "expense", "debit")
	bank.Set("gifi_code", "1000")
	revenue.Set("gifi_code", "8000")
	expense.Set("gifi_code", "9270")
	env.save(bank, "bank mapping")
	env.save(revenue, "revenue mapping")
	env.save(expense, "expense mapping")
	env.company.Set("name", "Société Montréal")
	env.company.Set("timezone", "America/Toronto")
	env.save(env.company, "company display")
	postTrialBalanceEntry(t, svc, env.actor, env.company.Id, "2025-06-01", balancedTwoLine(8101, 8102, 100_000))
	postTrialBalanceEntry(t, svc, env.actor, env.company.Id, "2026-01-05", balancedTwoLine(8101, 8102, 50_005))
	postTrialBalanceEntry(t, svc, env.actor, env.company.Id, "2026-02-05", balancedTwoLine(8103, 8101, 12_347))

	at := time.Date(2027, time.February, 3, 19, 5, 0, 0, time.UTC)
	export := func(from string) (ledger.GIFIFile, error) {
		return svc.ExportGIFI(ctx, env.actor, env.company.Id, from, "2026-12-31", "test", at)
	}
	file, err := export("2026-01-01")
	if err != nil {
		t.Fatal(err)
	}
	header := `"GIFI01","0001","ASCII","-","L","LineLedger","","","","","LineLedger","test","02","","Societe Montreal","","","","","","","202612310900","202702031405",""`
	want := header + "\r\n" + "\"1000\",1376.58\r\n\"3600\",1376.58\r\n\"8000\",500.05\r\n\"9270\",123.47\r\n"
	if file.Filename != "journal-alpha-gifi-2026-12-31.gfi" || string(file.Content) != want {
		t.Fatalf("export %q: %q", file.Filename, file.Content)
	}
	if _, err := export("2026-02-01"); !errors.Is(err, ledger.ErrGIFIExport) {
		t.Fatalf("partial fiscal year start: %v", err)
	}
	expense.Set("gifi_code", "9368")
	env.save(expense, "unmapped expense")
	if _, err := export("2026-01-01"); !errors.Is(err, ledger.ErrGIFIExport) || !strings.Contains(err.Error(), "6010") {
		t.Fatalf("unmapped expense: %v", err)
	}
}
