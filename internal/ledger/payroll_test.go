package ledger_test

import (
	"context"
	"strings"
	"testing"

	"github.com/compdani/lineledger/internal/audit"
	"github.com/compdani/lineledger/internal/ledger"
)

func TestPayRunOntarioAndQuebecPostVoidAndSINEncryption(t *testing.T) {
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
		RateCents: 7800000, VacationRateBps: 400, SIN: "123-456-789", Active: true,
	})
	if err != nil || !profON.HasSIN {
		t.Fatalf("save ON profile = %+v, err=%v", profON, err)
	}
	// Verify plaintext SIN is never stored in SQLite.
	rawProf, err := env.app.FindFirstRecordByFilter(ledger.CollectionEmployeePayrollProfiles, "public_id = {:id}", map[string]any{"id": profON.ID})
	if err != nil || strings.Contains(rawProf.GetString("sin_encrypted"), "123-456-789") || !strings.HasPrefix(rawProf.GetString("sin_encrypted"), "v1:") {
		t.Fatalf("SIN not properly encrypted at rest: %q", rawProf.GetString("sin_encrypted"))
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
