package postingtest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"github.com/compdani/lineledger/internal/jobs"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/web"
)

// With "use only the backup's accounts", built-in accounts take over the
// backup's matching accounts (number and name), a kept built-in account moves
// off a number the backup uses, and unused starting accounts are removed.
func TestQuickBooksBackupChartOnlyReplacesStartingChart(t *testing.T) {
	e := newParityEnv(t)
	web.RegisterQuickBooksJobs(e.router, e.policy, e.service)
	var err error
	if e.mux, err = e.router.BuildMux(); err != nil {
		t.Fatal(err)
	}
	recordCompanyStepUp(t, e.app, e.ownerTok)
	var newCompany struct {
		ID string `json:"id"`
	}
	e.json(http.MethodPost, "/api/lineledger/companies",
		`{"name":"Chart Only Co","region":"WA","start_mode":"import","import_mode":"full_history"}`, e.ownerTok, http.StatusCreated, &newCompany)
	if e.company, err = e.app.FindRecordById("companies", newCompany.ID); err != nil {
		t.Fatal(err)
	}
	base := e.base(e.company.GetString("slug")) + "/import-from-quickbooks"
	var run ledger.QuickBooksMigrationRun
	e.json(http.MethodGet, base+"/run?mode=full_history", "", e.ownerTok, http.StatusOK, &run)
	e.json(http.MethodPatch, base+"/run/setup", `{"backup_chart_only":true}`, e.ownerTok, http.StatusOK, &run)
	if !run.BackupChartOnly {
		t.Fatalf("setup did not keep the choice: %+v", run)
	}

	// Type codes: 1 AR, 2 OCASSET, 7 OCLIAB, 9 EQUITY, 12 EXP.
	data := syntheticQuickBooksBackup(
		syntheticBackupAccount(1, 0, 1, "1200", "Accounts Receivable"),
		syntheticBackupAccount(2, 0, 2, "1499", "Undeposited Funds"),
		syntheticBackupAccount(3, 0, 7, "2300", "Payroll Liabilities"),
		syntheticBackupAccount(4, 0, 9, "3000", "Opening Bal Equity"),
		syntheticBackupAccount(5, 0, 9, "3900", "Retained Earnings"),
		syntheticBackupAccount(6, 0, 12, "6000", "Rent"),
	)
	backupPath := base + "/run/" + run.ID + "/backup"
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("fencing_token", strconv.Itoa(run.FencingToken))
	part, _ := form.CreateFormFile("file", "company.qbb")
	_, _ = part.Write(data)
	_ = form.Close()
	req := httptest.NewRequest(http.MethodPost, backupPath, &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+e.ownerTok)
	var job ledger.QuickBooksJobView
	decodeInto(t, serveJSON(e, req, http.StatusAccepted).Body.Bytes(), &job)
	for {
		found, err := jobs.RunOne(context.Background(), e.app, e.service.QuickBooksHandlers()[1])
		if err != nil {
			t.Fatal(err)
		}
		if !found {
			break
		}
	}
	chartPath := backupPath + "/" + job.ID + "/chart"
	call := func(action string, in ledger.QuickBooksBackupChartRequest, out any) {
		t.Helper()
		raw, _ := json.Marshal(in)
		e.json(http.MethodPost, chartPath+"/"+action, string(raw), e.ownerTok, http.StatusOK, out)
	}
	chartReq := ledger.QuickBooksBackupChartRequest{
		Fence: run.FencingToken, SourceHash: fmt.Sprintf("%x", sha256.Sum256(data)), SelectedIDs: []uint32{1, 2, 3, 4, 5, 6},
	}
	var plan ledger.QuickBooksBackupChartPlan
	call("preview", chartReq, &plan)
	if plan.Approval == "" || len(plan.Result.Errors) != 0 {
		t.Fatalf("preview: %+v", plan.Result)
	}
	got := map[string]string{}
	for _, row := range plan.Result.Starter {
		got[row.Name] = row.Action + " " + row.Reason + " " + row.NewCode + " " + row.NewName
	}
	want := map[string]string{
		"Checking":               "removed   ",
		"Accounts Receivable":    "adopted  1200 Accounts Receivable",
		"Undeposited Funds":      "adopted  1499 Undeposited Funds",
		"Opening Balance Equity": "adopted  3000 Opening Bal Equity",
		// Already the backup's number and name: nothing to change.
		"Retained Earnings":               "",
		"Employee Reimbursements Payable": "kept required 2301 ",
	}
	for name, expected := range want {
		if got[name] != expected {
			t.Errorf("starting account %q: got %q, want %q", name, got[name], expected)
		}
	}
	// Nothing changes before the commit.
	countAccounts := func() int {
		var n int
		if err := e.app.DB().NewQuery("SELECT COUNT(*) FROM accounts WHERE company = {:c}").Bind(dbx.Params{"c": e.company.Id}).Row(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := countAccounts()
	if plan.Result.Summary.WouldCreate != 2 || plan.Result.Summary.SkippedExisting != 4 {
		t.Fatalf("summary: %+v", plan.Result.Summary)
	}

	chartReq.Approval, chartReq.Destination = plan.Approval, plan.Destination
	call("commit", chartReq, nil)
	if after := countAccounts(); after != before+2-1 {
		t.Fatalf("accounts: %d before, %d after commit", before, after)
	}
	var rows []struct {
		Code    string `db:"code"`
		Name    string `db:"name"`
		Subtype string `db:"subtype"`
		System  bool   `db:"is_system"`
	}
	if err := e.app.DB().NewQuery("SELECT code, name, subtype, is_system FROM accounts WHERE company = {:c} ORDER BY code").
		Bind(dbx.Params{"c": e.company.Id}).All(&rows); err != nil {
		t.Fatal(err)
	}
	byCode := map[string]string{}
	for _, row := range rows {
		byCode[row.Code] = fmt.Sprintf("%s/%s/%v", row.Name, row.Subtype, row.System)
	}
	for code, expected := range map[string]string{
		"1200": "Accounts Receivable/accounts_receivable/true",
		"1499": "Undeposited Funds/undeposited_funds/true",
		"2300": "Payroll Liabilities/current_liability/false",
		"2301": "Employee Reimbursements Payable/current_liability/true",
		"3000": "Opening Bal Equity/equity/false",
		"3900": "Retained Earnings/retained_earnings/true",
		"6000": "Rent/expense/false",
	} {
		if byCode[code] != expected {
			t.Errorf("account %s: got %q, want %q (chart %v)", code, byCode[code], expected, byCode)
		}
	}
	if _, ok := byCode["1000"]; ok {
		t.Errorf("the unused Checking account was not removed: %v", byCode)
	}

	// The restored chart is recognized again, and nothing else moves.
	chartReq.Approval, chartReq.Destination = "", ""
	plan = ledger.QuickBooksBackupChartPlan{}
	call("preview", chartReq, &plan)
	if plan.Result.Summary.WouldCreate != 0 || plan.Result.Summary.SkippedExisting != 6 || len(plan.Result.Errors) != 0 {
		t.Fatalf("second preview: %+v", plan.Result)
	}
	for _, row := range plan.Result.Starter {
		if row.Action != ledger.QuickBooksStarterKept || row.NewCode != "" {
			t.Errorf("second preview changes a starting account: %+v", row)
		}
	}
}
