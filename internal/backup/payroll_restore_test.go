package backup

import (
	"reflect"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/ledger"
)

// A calculated run whose fingerprint includes a previous run's JSON snapshots
// must be postable after restore and produce the same cents as the source.
func TestBackupRestoresCalculatedPayRunYTDFingerprint(t *testing.T) {
	source := backupApp(t)
	_, actor := fixtureUser(t, source, "payroll-source@example.test")
	company := fixtureCompany(t, source, actor, "Payroll Restore")
	j := ledger.NewService(source, testPolicy)

	employee, err := j.SaveContact(t.Context(), actor, company.Id, ledger.ContactInput{
		DisplayName: "Pat Employee", IsEmployee: true, Active: true,
	})
	check(t, err)
	_, err = j.SaveEmployeePayrollProfile(t.Context(), actor, company.Id, ledger.EmployeePayrollProfileInput{
		ContactID: employee.ID, PayFrequency: "biweekly", PayType: "hourly", RateCents: 2400, Active: true,
	})
	check(t, err)
	_, err = ledger.BackfillPayrollAccounts(t.Context(), source, company.Id)
	check(t, err)
	liability := findRecord(t, source, "accounts", "company = {:c} && code >= '2000' && code < '2999' && type = 'liability'", dbx.Params{"c": company.Id})
	check(t, j.SetPayrollRecurringItems(t.Context(), actor, company.Id, employee.ID, []ledger.PayrollRecurringItem{{
		Kind: "deduction", Code: "health", Name: "Health premium", CalcType: "fixed", AmountCents: 1250, Active: true,
		LiabilityAccountID: liability.GetInt64("public_id"),
	}}))

	run := func(start, end, pay string) ledger.PayRunResult {
		t.Helper()
		result, err := j.CreateAndCalculatePayRun(t.Context(), actor, company.Id, ledger.PayRunInput{
			PayFrequency: "biweekly", PeriodStart: start, PeriodEnd: end, PayDate: pay,
			Items: []ledger.PayRunLineInput{{ContactID: employee.ID, Hours: "40"}},
		})
		check(t, err)
		return result
	}
	first := run("2026-01-01", "2026-01-14", "2026-01-15")
	_, err = ledger.BackfillPayrollAccounts(t.Context(), source, company.Id)
	check(t, err)
	_, err = j.PostPayRun(t.Context(), actor, company.Id, first.ID, ledger.PayRunPostingAccounts{})
	check(t, err)
	second := run("2026-01-15", "2026-01-28", "2026-01-30")

	filename, keys := writeExport(t, source, company.Id)
	sourceItem := payRunItem(t, source, company.Id, second.ID)
	sourceHash, sourceJSON := sourceItem.GetString("ytd_basis_hash"), sourceItem.GetString("recurring_deductions")
	if sourceHash == "" || sourceJSON == "" {
		t.Fatal("fixture did not store a YTD basis")
	}

	posted, err := j.PostPayRun(t.Context(), actor, company.Id, second.ID, ledger.PayRunPostingAccounts{})
	check(t, err)

	dest := backupApp(t)
	importer, destActor := fixtureUser(t, dest, "payroll-importer@example.test")
	// Another company shifts every restored public ID.
	fixtureCompany(t, dest, destActor, "Earlier Company")
	created, err := Restore(t.Context(), dest, filename, keys, importer.Id)
	check(t, err)
	restoredRun := findRecord(t, dest, "pay_runs", "company = {:c} && pay_run_no = {:n}",
		dbx.Params{"c": created.ID, "n": second.PayRunNo})
	restoredItem := payRunItem(t, dest, created.ID, restoredRun.GetInt64("public_id"))
	restoredHash, restoredJSON := restoredItem.GetString("ytd_basis_hash"), restoredItem.GetString("recurring_deductions")
	if restoredHash != sourceHash {
		t.Fatalf("restore changed the year-to-date basis\nsource=%s %s\nrestored=%s %s",
			sourceHash, sourceJSON, restoredHash, restoredJSON)
	}
	restored := ledger.NewService(dest, testPolicy)
	reposted, err := restored.PostPayRun(t.Context(), destActor, created.ID, restoredRun.GetInt64("public_id"), ledger.PayRunPostingAccounts{})
	check(t, err)

	// A run that was already stale in the source must stay refused.
	stale := run("2026-01-29", "2026-02-11", "2026-02-13")
	staleItem := payRunItem(t, source, company.Id, stale.ID)
	staleItem.Set("ytd_basis_hash", "stale")
	check(t, source.Save(staleItem))
	staleFile, staleKeys := writeExport(t, source, company.Id)
	staleDest := backupApp(t)
	staleImporter, staleActor := fixtureUser(t, staleDest, "payroll-stale@example.test")
	staleCompany, err := Restore(t.Context(), staleDest, staleFile, staleKeys, staleImporter.Id)
	check(t, err)
	staleRun := findRecord(t, staleDest, "pay_runs", "company = {:c} && pay_run_no = {:n}",
		dbx.Params{"c": staleCompany.ID, "n": stale.PayRunNo})
	if _, err := ledger.NewService(staleDest, testPolicy).PostPayRun(t.Context(), staleActor, staleCompany.ID,
		staleRun.GetInt64("public_id"), ledger.PayRunPostingAccounts{}); err == nil {
		t.Fatal("restore made a stale pay run postable")
	}

	posted.ID, reposted.ID = 0, 0
	posted.PayRunNo, reposted.PayRunNo = "", ""
	posted.JournalEntryID, reposted.JournalEntryID = 0, 0
	for i := range posted.Items {
		posted.Items[i].ID = 0
		reposted.Items[i].ID = 0
	}
	if !reflect.DeepEqual(posted, reposted) {
		t.Fatalf("restored posting differs\nsource=%+v\nrestored=%+v", posted, reposted)
	}
}

func payRunItem(t *testing.T, app core.App, company string, runPublicID int64) *core.Record {
	t.Helper()
	run := findRecord(t, app, "pay_runs", "company = {:c} && public_id = {:r}", dbx.Params{"c": company, "r": runPublicID})
	return findRecord(t, app, "pay_run_items", "company = {:c} && pay_run = {:run}", dbx.Params{"c": company, "run": run.Id})
}

func findRecord(t *testing.T, app core.App, collection, filter string, params dbx.Params) *core.Record {
	t.Helper()
	record, err := app.FindFirstRecordByFilter(collection, filter, params)
	check(t, err)
	return record
}
