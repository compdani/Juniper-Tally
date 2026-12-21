package ledger_test

import (
	"context"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"github.com/compdani/lineledger/internal/ledger"
)

// TestPayRunSameDayAccrualRespectsAnnualCap proves an earlier posted run on
// the same pay date counts toward a policy's annual cap.
func TestPayRunSameDayAccrualRespectsAnnualCap(t *testing.T) {
	env := newAccountEnv(t)
	svc := ledger.NewService(env.app, env.access)
	ctx := context.Background()
	for _, code := range []string{"2430", "2440"} {
		env.insertAccount(t, env.company, mustPayrollCode(t, code), code, code, "liability", "current_liability", "credit", true)
	}
	for _, code := range []string{"6200", "6230"} {
		env.insertAccount(t, env.company, mustPayrollCode(t, code), code, code, "expense", "expense", "debit", true)
	}
	emp, err := svc.SaveContact(ctx, env.actor, env.company.Id, ledger.ContactInput{DisplayName: "Same-day employee", IsEmployee: true, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := svc.SaveEmployeePayrollProfile(ctx, env.actor, env.company.Id, ledger.EmployeePayrollProfileInput{
		ContactID: emp.ID, PayFrequency: "biweekly", PayType: "salary", Active: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	rawProfile, err := env.app.FindFirstRecordByFilter(ledger.CollectionEmployeePayrollProfiles, "public_id = {:id}", dbx.Params{"id": profile.ID})
	if err != nil {
		t.Fatal(err)
	}
	save := func(collection string, fields map[string]any) *core.Record {
		t.Helper()
		col, err := env.app.FindCollectionByNameOrId(collection)
		if err != nil {
			t.Fatal(err)
		}
		record := core.NewRecord(col)
		record.Set("company", env.company.Id)
		for key, value := range fields {
			record.Set(key, value)
		}
		if err := env.app.Save(record); err != nil {
			t.Fatal(err)
		}
		return record
	}
	policy := save("time_off_policies", map[string]any{
		"public_id": 201, "code": "paid_leave", "name": "Paid leave", "unit": "dollars", "accrual_method": "per_pay_period",
		"rate_hundredths": 200, "annual_cap_cents": "3300", "is_active": true,
	})
	save("employee_time_off_policies", map[string]any{"profile": rawProfile.Id, "policy": policy.Id, "is_active": true})

	input := ledger.PayRunInput{PayFrequency: "biweekly", PeriodStart: "2026-02-01", PeriodEnd: "2026-02-14", PayDate: "2026-02-15",
		Items: []ledger.PayRunLineInput{{ContactID: emp.ID, RegularPayCents: 200000}}}
	first, err := svc.CreateAndCalculatePayRun(ctx, env.actor, env.company.Id, input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.CreateAndCalculatePayRun(ctx, env.actor, env.company.Id, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PostPayRun(ctx, env.actor, env.company.Id, first.ID, ledger.PayRunPostingAccounts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RecalculatePayRun(ctx, env.actor, env.company.Id, second.ID, input); err != nil {
		t.Fatal(err)
	}
	accrued := func(runID int64) int64 {
		t.Helper()
		var total int64
		if err := env.app.DB().NewQuery(`
			SELECT COALESCE(SUM(a.amount_cents), 0) FROM pay_run_line_accruals a
			JOIN pay_run_items i ON i.id = a.pay_run_item
			JOIN pay_runs r ON r.id = i.pay_run
			WHERE r.company = {:company} AND r.public_id = {:run} AND a.code = 'paid_leave'`).
			Bind(dbx.Params{"company": env.company.Id, "run": runID}).Row(&total); err != nil {
			t.Fatal(err)
		}
		return total
	}
	if got := accrued(first.ID); got != 3300 {
		t.Fatalf("first run accrual = %d, want 3300 (capped)", got)
	}
	if got := accrued(second.ID); got != 0 {
		t.Fatalf("same-day second run accrued %d past the annual cap", got)
	}
}

// TestBankedTimeTakenAfterRaiseNeverDrivesLiabilityNegative proves taking
// banked hours at a raised rate relieves only the accrued liability; the
// raise's excess stays in wage expense.
func TestBankedTimeTakenAfterRaiseNeverDrivesLiabilityNegative(t *testing.T) {
	env := newAccountEnv(t)
	ctx := context.Background()
	svc := ledger.NewService(env.app, env.access)
	if _, err := ledger.BackfillPayrollAccounts(ctx, env.app, env.company.Id); err != nil {
		t.Fatal(err)
	}
	env.company.Set("payroll_banked_overtime_liability", true)
	if err := env.app.Save(env.company); err != nil {
		t.Fatal(err)
	}
	employee, err := svc.SaveContact(ctx, env.actor, env.company.Id, ledger.ContactInput{DisplayName: "Raised employee", IsEmployee: true, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	profile := ledger.EmployeePayrollProfileInput{ContactID: employee.ID, PayFrequency: "biweekly", PayType: "hourly",
		RateCents: 2500, Active: true, BankedOvertimeEnabled: true, BankedOvertimeAgreementDate: "2026-01-01"}
	if _, err := svc.SaveEmployeePayrollProfile(ctx, env.actor, env.company.Id, profile); err != nil {
		t.Fatal(err)
	}
	bank := ledger.PayRunInput{PayFrequency: "biweekly", PeriodStart: "2026-03-01", PeriodEnd: "2026-03-14", PayDate: "2026-03-15",
		Items: []ledger.PayRunLineInput{{ContactID: employee.ID, Hours: "80",
			ManualEarnings: []ledger.PayrollManualEarningInput{{Code: "overtime_banked", Hours: "4"}}}}}
	run, err := svc.CreateAndCalculatePayRun(ctx, env.actor, env.company.Id, bank)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PostPayRun(ctx, env.actor, env.company.Id, run.ID, ledger.PayRunPostingAccounts{}); err != nil {
		t.Fatal(err)
	}
	if got := accountByCode(t, env.app, env.company.Id, "2435").GetInt64("balance_cents"); got != 15000 {
		t.Fatalf("banked overtime liability = %d", got)
	}

	profile.RateCents = 5000
	if _, err := svc.SaveEmployeePayrollProfile(ctx, env.actor, env.company.Id, profile); err != nil {
		t.Fatal(err)
	}
	take := ledger.PayRunInput{PayFrequency: "biweekly", PeriodStart: "2026-03-15", PeriodEnd: "2026-03-28", PayDate: "2026-03-29",
		Items: []ledger.PayRunLineInput{{ContactID: employee.ID, Hours: "74",
			ManualEarnings: []ledger.PayrollManualEarningInput{{Code: "banked", Hours: "6"}}}}}
	taken, err := svc.CreateAndCalculatePayRun(ctx, env.actor, env.company.Id, take)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PostPayRun(ctx, env.actor, env.company.Id, taken.ID, ledger.PayRunPostingAccounts{}); err != nil {
		t.Fatal(err)
	}
	if got := accountByCode(t, env.app, env.company.Id, "2435").GetInt64("balance_cents"); got != 0 {
		t.Fatalf("banked overtime liability after taking at a raised rate = %d, want 0", got)
	}
}
