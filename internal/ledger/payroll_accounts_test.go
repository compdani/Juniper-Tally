package ledger_test

import (
	"context"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/ledger"
)

// Several setup charts use payroll's usual numbers for other accounts. Payroll
// must leave those alone and keep its own.
func TestPayrollAccountsIgnoreUnrelatedAccountsWithTheSameNumber(t *testing.T) {
	env := newAccountEnv(t)
	ctx := context.Background()
	env.insertAccount(t, env.company, 9951, "6200", "Tools & Small Equipment", "expense", "expense", "debit", false)
	env.insertAccount(t, env.company, 9952, "6210", "Vehicle & Fuel", "expense", "expense", "debit", false)
	env.insertAccount(t, env.company, 9953, "2420", "Tips Payable", "liability", "current_liability", "credit", false)
	env.insertAccount(t, env.company, 9954, "6260", "Employee benefits", "expense", "expense", "debit", false)

	if count, err := ledger.BackfillPayrollAccounts(ctx, env.app, env.company.Id); err != nil || count != 9 {
		t.Fatalf("backfill created %d accounts: %v", count, err)
	}
	for code, name := range map[string]string{
		"6200": "Tools & Small Equipment", "6210": "Vehicle & Fuel", "2420": "Tips Payable",
	} {
		account := accountByCode(t, env.app, env.company.Id, code)
		if account.GetString("name") != name || account.GetString("payroll_roles") != "" {
			t.Fatalf("payroll took over %s: %s %q", code, account.GetString("name"), account.GetString("payroll_roles"))
		}
	}
	for code, role := range map[string]string{"6201": "6200", "6211": "6210", "2421": "2420", "6260": "6260"} {
		if got := accountByCode(t, env.app, env.company.Id, code).GetString("payroll_roles"); got != role {
			t.Fatalf("account %s payroll role = %q, want %q", code, got, role)
		}
	}

	// The mark holds after the account is renumbered and renamed.
	wages := accountByCode(t, env.app, env.company.Id, "6201")
	wages.Set("code", "7100")
	wages.Set("name", "Crew pay")
	if err := env.app.Save(wages); err != nil {
		t.Fatal(err)
	}
	if count, err := ledger.BackfillPayrollAccounts(ctx, env.app, env.company.Id); err != nil || count != 0 {
		t.Fatalf("second backfill created %d accounts: %v", count, err)
	}
}

// Pay runs posted by earlier versions chose accounts by number alone.
func TestFindPayrollMispostsListsOnlyUnrelatedAccounts(t *testing.T) {
	env := newAccountEnv(t)
	ctx := context.Background()
	tools := env.insertAccount(t, env.company, 9951, "6200", "Tools & Small Equipment", "expense", "expense", "debit", false)
	net := env.insertAccount(t, env.company, 9952, "2440", "Net pay clearing", "liability", "current_liability", "credit", false)
	save := func(collection string, fields map[string]any) *core.Record {
		t.Helper()
		col, err := env.app.FindCollectionByNameOrId(collection)
		if err != nil {
			t.Fatal(err)
		}
		rec := core.NewRecord(col)
		fields["company"] = env.company.Id
		rec.Load(fields)
		if err := env.app.Save(rec); err != nil {
			t.Fatalf("save %s: %v", collection, err)
		}
		return rec
	}
	entry := save("journal_entries", map[string]any{"public_id": 1, "entry_no": "JE-1", "entry_date": "2026-01-31", "is_posted": true, "revision": 1, "source_kind": "pay_run"})
	for i, line := range []map[string]any{{"account": tools.Id, "debit_cents": 4000}, {"account": net.Id, "credit_cents": 4000}} {
		line["public_id"], line["journal_entry"], line["entry_date"], line["is_posted"], line["line_order"] = i+1, entry.Id, "2026-01-31", true, i
		save("journal_lines", line)
	}
	save("pay_runs", map[string]any{"public_id": 1, "pay_run_no": "RUN-1", "pay_frequency": "monthly", "period_start": "2026-01-01",
		"period_end": "2026-01-31", "pay_date": "2026-01-31", "status": "posted", "journal_entry": entry.Id})
	found, err := ledger.FindPayrollMisposts(ctx, env.app, env.company.Id)
	if err != nil || len(found) != 1 || found[0].Code != "6200" || found[0].Runs != 1 || found[0].DebitCents != 4000 {
		t.Fatalf("misposts = %+v, %v", found, err)
	}
}
