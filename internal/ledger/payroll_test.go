package ledger_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/audit"
	"github.com/compdani/lineledger/internal/ledger"
)

// Mirrors the mixed-province checks in tests/Feature/Payroll/PayRunPostingTest.php
// and the encrypted storage check in tests/Feature/Payroll/SinValidationTest.php.
func TestPayRunOntarioAndQuebecPostVoidAndSINEncryption(t *testing.T) {
	t.Setenv("LINELEDGER_PAYROLL_SIN_KEY", "0123456789abcdef0123456789abcdef")
	env := newAccountEnv(t)
	svc := ledger.NewService(env.app, env.access)
	ctx := context.Background()

	env.insertAccount(t, env.company, 9901, "2400", "CPP Payable", "liability", "current_liability", "credit", true)
	env.insertAccount(t, env.company, 9902, "2410", "EI Payable", "liability", "current_liability", "credit", true)
	env.insertAccount(t, env.company, 9903, "2420", "Income Tax Payable", "liability", "current_liability", "credit", true)
	env.insertAccount(t, env.company, 9904, "2421", "Quebec Income Tax Payable", "liability", "current_liability", "credit", true)
	env.insertAccount(t, env.company, 9905, "2422", "QPP Payable", "liability", "current_liability", "credit", true)
	env.insertAccount(t, env.company, 9906, "2423", "QPIP Payable", "liability", "current_liability", "credit", true)
	env.insertAccount(t, env.company, 9907, "2440", "Net Pay Clearing", "liability", "current_liability", "credit", true)
	env.insertAccount(t, env.company, 9908, "6200", "Wages Expense", "expense", "expense", "debit", false)
	env.insertAccount(t, env.company, 9909, "6210", "Employer Payroll Taxes", "expense", "expense", "debit", false)

	empON, err := svc.SaveContact(ctx, env.actor, env.company.Id, ledger.ContactInput{DisplayName: "Alice ON", IsEmployee: true, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	empQC, err := svc.SaveContact(ctx, env.actor, env.company.Id, ledger.ContactInput{DisplayName: "Benoit QC", IsEmployee: true, Active: true})
	if err != nil {
		t.Fatal(err)
	}

	profON, err := svc.SaveEmployeePayrollProfile(ctx, env.actor, env.company.Id, ledger.EmployeePayrollProfileInput{
		ContactID: empON.ID, Province: "ON", PayFrequency: "biweekly", PayType: "salary",
		RateCents: 7800000, VacationRateBps: 400, SIN: "046-454-286", Active: true,
	})
	if err != nil || !profON.HasSIN {
		t.Fatalf("save ON profile = %+v, err=%v", profON, err)
	}
	// Verify plaintext SIN is never stored in SQLite.
	rawProf, err := env.app.FindFirstRecordByFilter(ledger.CollectionEmployeePayrollProfiles, "public_id = {:id}", map[string]any{"id": profON.ID})
	if err != nil || strings.Contains(rawProf.GetString("sin_encrypted"), "046454286") || !strings.HasPrefix(rawProf.GetString("sin_encrypted"), "v2:") {
		t.Fatal("SIN not properly encrypted at rest")
	}

	if _, err := svc.SaveEmployeePayrollProfile(ctx, env.actor, env.company.Id, ledger.EmployeePayrollProfileInput{
		ContactID: empQC.ID, Province: "QC", PayFrequency: "biweekly", PayType: "hourly",
		RateCents: 4000, VacationRateBps: 400, Active: true,
	}); err != nil {
		t.Fatalf("save QC profile: %v", err)
	}

	run, err := svc.CreateAndCalculatePayRun(ctx, env.actor, env.company.Id, ledger.PayRunInput{
		PayFrequency: "biweekly", PeriodStart: "2026-02-01", PeriodEnd: "2026-02-14", PayDate: "2026-02-15",
		Items: []ledger.PayRunLineInput{
			{ContactID: empON.ID},
			{ContactID: empQC.ID, Hours: "75.0000"},
		},
	})
	if err != nil || len(run.Items) != 2 || run.GrossCents <= 0 || run.NetCents >= run.GrossCents {
		t.Fatalf("calculate pay run = %+v, err=%v", run, err)
	}
	if run.Items[0].CPPCents <= 0 || run.Items[1].QPPCents <= 0 || run.Items[1].QPIPCents <= 0 || run.Items[1].QuebecTaxCents <= 0 {
		t.Fatalf("unexpected ON/QC pay items: %+v", run.Items)
	}

	posted, err := svc.PostPayRun(ctx, env.actor, env.company.Id, run.ID, ledger.PayRunPostingAccounts{
		WagesExpenseAccountID:       9908,
		EmployerTaxExpenseAccountID: 9909,
		CPPPayableAccountID:         9901,
		EIPayableAccountID:          9902,
		IncomeTaxPayableAccountID:   9903,
		QuebecTaxPayableAccountID:   9904,
		QPPPayableAccountID:         9905,
		QPIPPayableAccountID:        9906,
		NetPayClearingAccountID:     9907,
	})
	if err != nil || posted.Status != "posted" || posted.JournalEntryID == 0 {
		t.Fatalf("post pay run = %+v, err=%v", posted, err)
	}
	if got := int64(accountByCode(t, env.app, env.company.Id, "6200").GetFloat("balance_cents")); got != int64(run.GrossCents) {
		t.Fatalf("wages expense = %d, want %d", got, run.GrossCents)
	}
	if got := int64(accountByCode(t, env.app, env.company.Id, "2440").GetFloat("balance_cents")); got != int64(run.NetCents) {
		t.Fatalf("net pay clearing = %d, want %d", got, run.NetCents)
	}

	// Voiding reverses every balance cleanly back to 0.
	voided, err := svc.VoidPayRun(ctx, env.actor, env.company.Id, run.ID)
	if err != nil || voided.Status != "voided" {
		t.Fatalf("void pay run = %+v, err=%v", voided, err)
	}
	for _, code := range []string{"2400", "2410", "2420", "2421", "2422", "2423", "2440", "6200", "6210"} {
		if got := int64(accountByCode(t, env.app, env.company.Id, code).GetFloat("balance_cents")); got != 0 {
			t.Fatalf("account %s balance = %d after voiding pay run, want 0", code, got)
		}
	}

	integrity, err := ledger.CheckIntegrity(ctx, env.app, env.company.Id)
	if err != nil || !integrity.OK {
		t.Fatalf("integrity = %+v, err=%v", integrity, err)
	}
	auditRep, err := audit.Verify(env.app, env.company.Id)
	if err != nil || !auditRep.OK {
		t.Fatalf("audit = %+v, err=%v", auditRep, err)
	}
}

// Mirrors tests/Feature/Payroll/YtdAnnualMaximumsTest.php,
// PayrollAccrualTest.php and the built-in accrual in VacationLiabilityReliefTest.php.
func TestPayRunYTDOrderStalenessAndVacationReversal(t *testing.T) {
	env := newAccountEnv(t)
	svc := ledger.NewService(env.app, env.access)
	ctx := context.Background()
	for _, code := range []string{"2400", "2410", "2420", "2430", "2440"} {
		env.insertAccount(t, env.company, mustPayrollCode(t, code), code, code, "liability", "current_liability", "credit", true)
	}
	for _, code := range []string{"6200", "6210", "6220", "6230"} {
		env.insertAccount(t, env.company, mustPayrollCode(t, code), code, code, "expense", "expense", "debit", true)
	}
	emp, err := svc.SaveContact(ctx, env.actor, env.company.Id, ledger.ContactInput{DisplayName: "Capped employee", IsEmployee: true, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := svc.SaveEmployeePayrollProfile(ctx, env.actor, env.company.Id, ledger.EmployeePayrollProfileInput{
		ContactID: emp.ID, Province: "ON", PayFrequency: "biweekly", PayType: "salary", Active: true,
		AccrueVacation: true, VacationRateBps: 400, OpeningBalancesAsOf: "2026-02-01",
		OpeningYTD: &ledger.PayrollYTDAmounts{CPP: 422000, CPP2: 41100, Pensionable: 7460000, EI: 111000, Insurable: 6800000},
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
	dollars := save("time_off_policies", map[string]any{
		"code": "paid_leave", "name": "Paid leave", "unit": "dollars", "accrual_method": "per_pay_period",
		"rate_hundredths": 200, "annual_cap_cents": "3300", "is_active": true,
	})
	hours := save("time_off_policies", map[string]any{
		"code": "sick", "name": "Sick leave", "unit": "hours", "accrual_method": "per_pay_period",
		"rate_hundredths": 400, "is_active": true,
	})
	for _, policy := range []*core.Record{dollars, hours} {
		save("employee_time_off_policies", map[string]any{"profile": rawProfile.Id, "policy": policy.Id, "is_active": true})
	}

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
	if row := first.Items[0]; row.CPPCents != 1045 || row.CPP2Cents != 500 || row.EICents != 1307 || row.VacationAccruedCents != 8000 || row.GrossCents != 200000 {
		t.Fatalf("first run: %+v", row)
	}
	if row := second.Items[0]; row.CPPCents != 0 || row.CPP2Cents != 0 || row.EICents != 0 {
		t.Fatalf("second run: %+v", row)
	}
	post := func(id int64) (ledger.PayRunResult, error) {
		return svc.PostPayRun(ctx, env.actor, env.company.Id, id, ledger.PayRunPostingAccounts{})
	}
	if _, err := post(second.ID); !errors.Is(err, ledger.ErrDocumentConflict) {
		t.Fatalf("posting same-day run out of order: %v", err)
	}
	posted, err := post(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := accountByCode(t, env.app, env.company.Id, "2430").GetInt64("balance_cents"); got != 11300 {
		t.Fatalf("vacation and policy payable after posting = %d", got)
	}
	env.company.Set("lock_date", "2026-02-15")
	if err := env.app.Save(env.company); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.VoidPayRun(ctx, env.actor, env.company.Id, first.ID); err != nil {
		t.Fatal(err)
	}
	journal, err := env.app.FindFirstRecordByFilter(ledger.CollectionJournalEntries, "public_id = {:id}", dbx.Params{"id": posted.JournalEntryID})
	if err != nil {
		t.Fatal(err)
	}
	reversal, err := env.app.FindRecordById(ledger.CollectionJournalEntries, journal.GetString("reversed_by_entry"))
	location, tzErr := time.LoadLocation(env.company.GetString("timezone"))
	if tzErr != nil {
		t.Fatal(tzErr)
	}
	if err != nil || reversal.GetString("entry_date") != journal.GetDateTime("voided_at").Time().In(location).Format(time.DateOnly) {
		t.Fatalf("reversal entry = %v, error = %v", reversal, err)
	}
	env.company.Set("lock_date", "")
	if err := env.app.Save(env.company); err != nil {
		t.Fatal(err)
	}
	if _, err := post(second.ID); !errors.Is(err, ledger.ErrDocumentConflict) || !strings.Contains(err.Error(), "year-to-date changed") {
		t.Fatalf("posting stale run: %v", err)
	}
	recalculated, err := svc.RecalculatePayRun(ctx, env.actor, env.company.Id, second.ID, input)
	if err != nil || recalculated.Items[0].CPPCents != 1045 {
		t.Fatalf("recalculation: %+v, %v", recalculated, err)
	}
	if got := accountByCode(t, env.app, env.company.Id, "2430").GetInt64("balance_cents"); got != 0 {
		t.Fatalf("vacation payable after reversal = %d", got)
	}
	for _, code := range []string{"vacation", "paid_leave", "sick"} {
		balance, err := env.app.FindFirstRecordByFilter("employee_accrual_balances", "company = {:company} && code = {:code}", dbx.Params{"company": env.company.Id, "code": code})
		if err != nil || balance.GetInt64("balance_cents") != 0 || balance.GetInt64("accrued_ytd_cents") != 0 ||
			balance.GetInt64("balance_hundredths") != 0 || balance.GetInt64("accrued_ytd_hundredths") != 0 {
			t.Fatalf("%s accrual balance after reversal: %v, %v", code, balance, err)
		}
	}
	if _, err := post(second.ID); err != nil {
		t.Fatal(err)
	}
}

func mustPayrollCode(t *testing.T, code string) int64 {
	t.Helper()
	id, err := strconv.ParseInt(code, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// Mirrors tests/Feature/Payroll/WorkersCompTest.php and
// tests/Feature/Payroll/PayrollRemittanceTest.php.
func TestPayrollPostedRemittancesAndWorkersCompCap(t *testing.T) {
	env := newAccountEnv(t)
	svc := ledger.NewService(env.app, env.access)
	ctx := context.Background()
	for _, code := range []string{"2400", "2410", "2420", "2421", "2422", "2423", "2424", "2425", "2426", "2440"} {
		env.insertAccount(t, env.company, mustPayrollCode(t, code), code, code, "liability", "current_liability", "credit", true)
	}
	for _, code := range []string{"6200", "6210", "6220", "6221", "6240", "6250", "6280"} {
		env.insertAccount(t, env.company, mustPayrollCode(t, code), code, code, "expense", "expense", "debit", true)
	}
	env.insertAccount(t, env.company, 9981, "9991", "Payroll bank", "asset", "bank", "debit", false)
	env.company.Set("qhsf_rate_bp", 165)
	env.company.Set("cnesst_rate_bp", 180)
	if err := env.app.Save(env.company); err != nil {
		t.Fatal(err)
	}
	maximum := ledger.Cents(250000)
	if err := svc.SaveWorkersCompSetting(ctx, env.actor, env.company.Id, "ON", ledger.WorkersCompSetting{RateBP: 150, AnnualMaxAssessableCents: &maximum, Active: true}); err != nil {
		t.Fatal(err)
	}
	var lines []ledger.PayRunLineInput
	for _, province := range []string{"ON", "QC"} {
		emp, err := svc.SaveContact(ctx, env.actor, env.company.Id, ledger.ContactInput{DisplayName: province + " employee", IsEmployee: true, Active: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.SaveEmployeePayrollProfile(ctx, env.actor, env.company.Id, ledger.EmployeePayrollProfileInput{
			ContactID: emp.ID, Province: province, PayFrequency: "biweekly", PayType: "salary", Active: true,
		}); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, ledger.PayRunLineInput{ContactID: emp.ID, RegularPayCents: 200000})
	}
	makeRun := func(start, end, date string, expectedWC ledger.Cents) ledger.PayRunResult {
		t.Helper()
		run, err := svc.CreateAndCalculatePayRun(ctx, env.actor, env.company.Id, ledger.PayRunInput{
			PayFrequency: "biweekly", PeriodStart: start, PeriodEnd: end, PayDate: date, Items: lines,
		})
		if err != nil {
			t.Fatal(err)
		}
		if run.Items[0].EmployerWorkersCompCents != expectedWC || run.Items[1].EmployerWorkersCompCents != 0 ||
			run.Items[1].EmployerQHSFCents != 3300 || run.Items[1].EmployerCNESSTCents != 3600 {
			t.Fatalf("employer levies: %+v", run.Items)
		}
		if _, err := svc.PostPayRun(ctx, env.actor, env.company.Id, run.ID, ledger.PayRunPostingAccounts{}); err != nil {
			t.Fatal(err)
		}
		return run
	}
	makeRun("2026-02-01", "2026-02-14", "2026-02-15", 3000)
	makeRun("2026-02-15", "2026-02-27", "2026-02-28", 750)
	for _, agency := range []string{"cra", "revenu_quebec", "workers_comp"} {
		input := ledger.PayrollRemittanceInput{
			Agency: agency, PeriodStart: "2026-02-01", PeriodEnd: "2026-02-28", DueDate: "2026-03-15", PaymentDate: "2026-03-13", BankAccountID: 9981,
		}
		paid, err := svc.RecordPayrollRemittance(ctx, env.actor, env.company.Id, input)
		if err != nil || paid.Status != "paid" || paid.TotalCents <= 0 {
			t.Fatalf("%s remittance: %+v, %v", agency, paid, err)
		}
		if agency == "workers_comp" && (paid.TotalCents != 3750 || paid.Breakdown["employee_count"] != 1) {
			t.Fatalf("workers' compensation summary: %+v", paid)
		}
		if agency == "revenu_quebec" && (paid.Breakdown["qhsf_cents"] != 6600 || paid.Breakdown["cnesst_cents"] != 7200) {
			t.Fatalf("Québec summary: %+v", paid)
		}
		if _, err := svc.RecordPayrollRemittance(ctx, env.actor, env.company.Id, input); !errors.Is(err, ledger.ErrDocumentConflict) {
			t.Fatalf("duplicate %s remittance: %v", agency, err)
		}
		if agency == "workers_comp" {
			if err := svc.VoidPayrollRemittance(ctx, env.actor, env.company.Id, paid.ID); err != nil {
				t.Fatal(err)
			}
			if got := accountByCode(t, env.app, env.company.Id, "2426").GetInt64("balance_cents"); got != 3750 {
				t.Fatalf("workers' compensation payable after reversal = %d", got)
			}
			if _, err := svc.RecordPayrollRemittance(ctx, env.actor, env.company.Id, input); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, code := range []string{"2400", "2410", "2420", "2421", "2422", "2423", "2424", "2425", "2426"} {
		if got := accountByCode(t, env.app, env.company.Id, code).GetInt64("balance_cents"); got != 0 {
			t.Fatalf("payable %s after remittance = %d", code, got)
		}
	}
}

// Mirrors the account seeding guarantees in tests/Feature/Payroll/PayrollFoundationTest.php.
func TestPayrollBackfillAccountsIsIdempotent(t *testing.T) {
	env := newAccountEnv(t)
	ctx := context.Background()
	env.insertAccount(t, env.company, 9955, "6200", "Existing wages", "expense", "expense", "debit", false)
	count, err := ledger.BackfillPayrollAccounts(ctx, env.app, env.company.Id)
	if err != nil || count != 24 {
		t.Fatalf("backfill created %d accounts: %v", count, err)
	}
	count, err = ledger.BackfillPayrollAccounts(ctx, env.app, env.company.Id)
	if err != nil || count != 0 {
		t.Fatalf("second backfill created %d accounts: %v", count, err)
	}
	existing := accountByCode(t, env.app, env.company.Id, "6200")
	if existing.GetString("name") != "Existing wages" || existing.GetBool("is_system") {
		t.Fatal("backfill changed the existing wages account")
	}
	wc := accountByCode(t, env.app, env.company.Id, "2426")
	if !wc.GetBool("is_system") || wc.GetString("subtype") != "current_liability" || wc.GetString("normal_balance") != "credit" {
		t.Fatal("backfill did not create the expected workers' compensation account")
	}
	if accountByCode(t, env.app, env.company.Id, "2450").GetBool("is_system") {
		t.Fatal("voluntary deduction accounts must remain selectable")
	}
}

// Mirrors the overtime and one-off bonus cases in
// tests/Feature/Payroll/RunTimeEarningsUiTest.php. Tax and premiums were
// generated by the Laravel PayrollDeductionEngine on the same breakdown.
func TestPayRunManualEarningsMatchLaravel(t *testing.T) {
	env := newAccountEnv(t)
	ctx := context.Background()
	svc := ledger.NewService(env.app, env.access)
	if _, err := ledger.BackfillPayrollAccounts(ctx, env.app, env.company.Id); err != nil {
		t.Fatal(err)
	}
	overtimeAccount := env.insertAccount(t, env.company, 9811, "7000", "Overtime", "expense", "expense", "debit", false)
	emp, err := svc.SaveContact(ctx, env.actor, env.company.Id, ledger.ContactInput{DisplayName: "Salaried employee", IsEmployee: true, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveEmployeePayrollProfile(ctx, env.actor, env.company.Id, ledger.EmployeePayrollProfileInput{
		ContactID: emp.ID, Province: "ON", PayFrequency: "biweekly", PayType: "salary", RateCents: 7800000, VacationRateBps: 400, Active: true,
	}); err != nil {
		t.Fatal(err)
	}
	input := ledger.PayRunInput{PayFrequency: "biweekly", PeriodStart: "2026-03-01", PeriodEnd: "2026-03-14", PayDate: "2026-03-15",
		Items: []ledger.PayRunLineInput{{ContactID: emp.ID, ManualEarnings: []ledger.PayrollManualEarningInput{
			{Code: "overtime", Hours: "4", ExpenseAccountID: overtimeAccount.GetInt64("public_id")},
			{Code: "bonus", AmountCents: 60000},
		}}},
	}
	run, err := svc.CreateAndCalculatePayRun(ctx, env.actor, env.company.Id, input)
	if err != nil {
		t.Fatal(err)
	}
	line := run.Items[0]
	if len(line.ManualEarnings) != 2 || line.ManualEarnings[0].AmountCents != 22500 || line.VacationPayCents != 15300 ||
		line.GrossCents != 397800 || line.NetPayCents != 287475 || line.CPPCents != 22868 || line.EICents != 6484 ||
		line.FederalTaxCents != 53964 || line.ProvincialTaxCents != 27009 {
		t.Fatalf("manual earnings payroll line: %+v", line)
	}
	if _, err := svc.PostPayRun(ctx, env.actor, env.company.Id, run.ID, ledger.PayRunPostingAccounts{}); err != nil {
		t.Fatal(err)
	}
	if got := accountByCode(t, env.app, env.company.Id, "7000").GetInt64("balance_cents"); got != 22500 {
		t.Fatalf("overtime expense = %d", got)
	}
	if got := accountByCode(t, env.app, env.company.Id, "6200").GetInt64("balance_cents"); got != 375300 {
		t.Fatalf("default wages expense = %d", got)
	}
}

// Mirrors tests/Feature/Payroll/TaxableBenefitTest.php and
// VacationLiabilityReliefTest.php. Amounts were checked with the Laravel oracle.
func TestPayrollRecurringBenefitDeductionAndAccruedPaySettlement(t *testing.T) {
	env := newAccountEnv(t)
	ctx := context.Background()
	svc := ledger.NewService(env.app, env.access)
	if _, err := ledger.BackfillPayrollAccounts(ctx, env.app, env.company.Id); err != nil {
		t.Fatal(err)
	}
	employee, err := svc.SaveContact(ctx, env.actor, env.company.Id, ledger.ContactInput{DisplayName: "Recurring employee", IsEmployee: true, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveEmployeePayrollProfile(ctx, env.actor, env.company.Id, ledger.EmployeePayrollProfileInput{
		ContactID: employee.ID, Province: "ON", PayFrequency: "biweekly", PayType: "salary", Active: true,
	}); err != nil {
		t.Fatal(err)
	}
	policies, err := env.app.FindCollectionByNameOrId("time_off_policies")
	if err != nil {
		t.Fatal(err)
	}
	policy := core.NewRecord(policies)
	for key, value := range map[string]any{"company": env.company.Id, "code": "leave_pay", "name": "Leave pay", "unit": "dollars",
		"accrual_method": "manual", "paid": true, "is_active": true} {
		policy.Set(key, value)
	}
	if err := env.app.Save(policy); err != nil {
		t.Fatal(err)
	}
	maxDeduction := ledger.Cents(3500)
	recurring := []ledger.PayrollRecurringItem{
		{Kind: "contribution", Code: "group_life", Name: "Group life insurance", Type: "insurance", AmountCents: 20000, Active: true},
		{Kind: "deduction", Code: "union", Name: "Union dues", Type: "union", AmountCents: 3500, AnnualMaximumCents: &maxDeduction, Active: true},
		{Kind: "accrual", Code: "leave_pay", Name: "Leave pay", CalcBasis: "dollars", AmountCents: 8000, Active: true},
	}
	if err := svc.SetPayrollRecurringItems(ctx, env.actor, env.company.Id, employee.ID, recurring); err != nil {
		t.Fatal(err)
	}
	first, err := svc.CreateAndCalculatePayRun(ctx, env.actor, env.company.Id, ledger.PayRunInput{
		PayFrequency: "biweekly", PeriodStart: "2026-03-01", PeriodEnd: "2026-03-14", PayDate: "2026-03-15",
		Items: []ledger.PayRunLineInput{{ContactID: employee.ID, RegularPayCents: 200000}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if row := first.Items[0]; row.GrossCents != 200000 || row.CPPCents != 12289 || row.EICents != 3260 ||
		row.FederalTaxCents != 18466 || row.ProvincialTaxCents != 10227 || row.NetPayCents != 152258 {
		t.Fatalf("recurring benefit calculation: %+v", row)
	}
	post := func(id int64) {
		t.Helper()
		if _, err := svc.PostPayRun(ctx, env.actor, env.company.Id, id, ledger.PayRunPostingAccounts{}); err != nil {
			t.Fatal(err)
		}
	}
	post(first.ID)
	report, err := svc.PayrollSlips(ctx, env.actor, env.company.Id, "t4", 2026)
	if err != nil || len(report.Slips) != 1 || report.Slips[0].Employment != 220000 ||
		report.Slips[0].OtherInformation["40"] != 20000 || report.Slips[0].OtherInformation["44"] != 3500 {
		t.Fatalf("T4 report: %+v, %v", report, err)
	}
	if got := accountByCode(t, env.app, env.company.Id, "2470").GetInt64("balance_cents"); got != 23500 {
		t.Fatalf("employee benefits liability = %d", got)
	}
	if err := svc.SetPayrollRecurringItems(ctx, env.actor, env.company.Id, employee.ID, recurring[:2]); err != nil {
		t.Fatal(err)
	}
	second, err := svc.CreateAndCalculatePayRun(ctx, env.actor, env.company.Id, ledger.PayRunInput{
		PayFrequency: "biweekly", PeriodStart: "2026-03-15", PeriodEnd: "2026-03-28", PayDate: "2026-03-29",
		Items: []ledger.PayRunLineInput{{ContactID: employee.ID, RegularPayCents: 200000,
			ManualEarnings: []ledger.PayrollManualEarningInput{{Code: "leave_pay", AmountCents: 10000}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Items[0].RecurringDeductions) != 0 {
		t.Fatal("annual recurring deduction maximum was exceeded")
	}
	post(second.ID)
	if got := accountByCode(t, env.app, env.company.Id, "2430").GetInt64("balance_cents"); got != 0 {
		t.Fatalf("leave payable after settlement = %d", got)
	}
	if got := accountByCode(t, env.app, env.company.Id, "6200").GetInt64("balance_cents"); got != 402000 {
		t.Fatalf("wages after settlement = %d", got)
	}
	if _, err := svc.VoidPayRun(ctx, env.actor, env.company.Id, second.ID); err != nil {
		t.Fatal(err)
	}
	if got := accountByCode(t, env.app, env.company.Id, "2430").GetInt64("balance_cents"); got != 8000 {
		t.Fatalf("leave payable after reversal = %d", got)
	}
	balance, err := env.app.FindFirstRecordByFilter("employee_accrual_balances", "company = {:company} && code = 'leave_pay'",
		dbx.Params{"company": env.company.Id})
	if err != nil || balance.GetInt64("balance_cents") != 8000 || balance.GetInt64("used_ytd_cents") != 0 {
		t.Fatalf("leave balance after reversal: %v, %v", balance, err)
	}
}

// Mirrors tests/Feature/Payroll/BankedTimeTest.php.
func TestPayRunBankedOvertimeLiabilityAndVoid(t *testing.T) {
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
	employee, err := svc.SaveContact(ctx, env.actor, env.company.Id, ledger.ContactInput{DisplayName: "Banked employee", IsEmployee: true, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	profile := ledger.EmployeePayrollProfileInput{ContactID: employee.ID, Province: "ON", PayFrequency: "biweekly", PayType: "hourly",
		RateCents: 2500, Active: true, BankedOvertimeEnabled: true}
	if _, err := svc.SaveEmployeePayrollProfile(ctx, env.actor, env.company.Id, profile); err != nil {
		t.Fatal(err)
	}
	input := ledger.PayRunInput{PayFrequency: "biweekly", PeriodStart: "2026-03-01", PeriodEnd: "2026-03-14", PayDate: "2026-03-15",
		Items: []ledger.PayRunLineInput{{ContactID: employee.ID, Hours: "80",
			ManualEarnings: []ledger.PayrollManualEarningInput{{Code: "overtime_banked", Hours: "4"}}}},
	}
	if _, err := svc.CreateAndCalculatePayRun(ctx, env.actor, env.company.Id, input); !errors.Is(err, ledger.ErrInvalidDocument) {
		t.Fatalf("banking without an agreement: %v", err)
	}
	profile.BankedOvertimeAgreementDate = "2026-01-01"
	if _, err := svc.SaveEmployeePayrollProfile(ctx, env.actor, env.company.Id, profile); err != nil {
		t.Fatal(err)
	}
	run, err := svc.CreateAndCalculatePayRun(ctx, env.actor, env.company.Id, input)
	if err != nil {
		t.Fatal(err)
	}
	if row := run.Items[0]; row.GrossCents != 200000 || row.ManualEarnings[0].BankedHoursHundredths != 600 || row.ManualEarnings[0].AmountCents != 0 {
		t.Fatalf("banked overtime earning: %+v", row)
	}
	if _, err := svc.PostPayRun(ctx, env.actor, env.company.Id, run.ID, ledger.PayRunPostingAccounts{}); err != nil {
		t.Fatal(err)
	}
	if got := accountByCode(t, env.app, env.company.Id, "2435").GetInt64("balance_cents"); got != 15000 {
		t.Fatalf("banked overtime liability = %d", got)
	}
	if _, err := svc.VoidPayRun(ctx, env.actor, env.company.Id, run.ID); err != nil {
		t.Fatal(err)
	}
	if got := accountByCode(t, env.app, env.company.Id, "2435").GetInt64("balance_cents"); got != 0 {
		t.Fatalf("banked overtime liability after void = %d", got)
	}
}
