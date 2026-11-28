package postingtest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/logger"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/audit"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/web"
	_ "github.com/compdani/lineledger/migrations"
)

// Mirrors tests/Feature/Payroll/PayRunPostingTest.php, SlipFinalizationTest.php,
// RoeXmlTest.php and SinValidationTest.php.
func TestPayrollRoutesCalculatePostVoidAndAuthorize(t *testing.T) {
	t.Setenv("LINELEDGER_PAYROLL_SIN_KEY", "0123456789abcdef0123456789abcdef")
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ClearBootstrap() })
	app.Settings().Logs.MaxDays = 7
	if err := app.RunAppMigrations(); err != nil {
		t.Fatal(err)
	}

	policy := access.New()
	router, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	service := ledger.NewService(app, policy)
	web.RegisterContactRoutes(router, policy, service)
	web.RegisterPayrollRoutes(router, policy, service)
	mux, err := router.BuildMux()
	if err != nil {
		t.Fatal(err)
	}

	company := saveJournalRouteRecord(t, app, "companies", map[string]any{
		"name": "Payroll Co", "slug": "pay-co", "active": true,
		"currency_code": "CAD", "timezone": "UTC", "fiscal_year_start_month": 1,
		"setup_completed_at": time.Now().UTC(),
	})
	staff := saveJournalRouteRecord(t, app, "users", map[string]any{
		"name": "Pay Owner", "email": "pay@example.test", "password": "Example!12345",
		"verified": true, "active": true,
	})
	saveJournalRouteRecord(t, app, "company_members", map[string]any{
		"company": company.Id, "user": staff.Id, "role": string(auth.RoleOwner), "active": true,
	})
	for _, doc := range policy.Options().RequiredLegalDocs {
		saveJournalRouteRecord(t, app, "legal_acceptances", map[string]any{
			"user": staff.Id, "document_key": doc.Key, "version": doc.Version,
			"accepted_at": time.Now().UTC(),
		})
	}
	token, err := staff.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}

	for _, a := range []struct {
		pubID                            int64
		code, name, typ, subtype, normal string
		sys                              bool
	}{
		{9951, "2400", "CPP Payable", "liability", "current_liability", "credit", true},
		{9952, "2410", "EI Payable", "liability", "current_liability", "credit", true},
		{9953, "2420", "Income Tax Payable", "liability", "current_liability", "credit", true},
		{9954, "2440", "Net Pay Clearing", "liability", "current_liability", "credit", true},
		{9955, "6200", "Wages Expense", "expense", "expense", "debit", false},
		{9956, "6210", "Employer Payroll Taxes", "expense", "expense", "debit", false},
		{9957, "1000", "Payroll bank", "asset", "bank", "debit", false},
	} {
		saveJournalRouteRecord(t, app, ledger.CollectionAccounts, map[string]any{
			"public_id": a.pubID, "company": company.Id, "code": a.code, "name": a.name,
			"type": a.typ, "subtype": a.subtype, "normal_balance": a.normal,
			"is_active": true, "is_system": a.sys, "balance_cents": 0,
		})
	}

	doJSON := func(method, path, body, authToken string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if authToken != "" {
			req.Header.Set("Authorization", "Bearer "+authToken)
		}
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s %s: status=%d want %d; body=%s", method, path, res.Code, want, res.Body)
		}
		return res
	}

	const base = web.APIPrefix + "/companies/pay-co"
	doJSON(http.MethodGet, base+"/payroll/pay-runs", "", "", http.StatusUnauthorized)

	empRes := doJSON(http.MethodPost, base+"/contacts", `{"display_name":"Clara ON","is_employee":true,"active":true}`, token, http.StatusCreated)
	var emp ledger.ContactResult
	if err := json.Unmarshal(empRes.Body.Bytes(), &emp); err != nil {
		t.Fatal(err)
	}

	doJSON(http.MethodPost, base+"/payroll/profiles",
		`{"contact_id":`+strconv.FormatInt(emp.ID, 10)+`,"province":"ON","pay_frequency":"biweekly","pay_type":"salary","rate_cents":7800000,"vacation_rate_bps":400,"sin":"046-454-286","active":true,"hire_date":"2026-01-01","default_hours_per_period":75}`,
		token, http.StatusOK)
	doJSON(http.MethodPost, base+"/payroll/profiles",
		`{"contact_id":`+strconv.FormatInt(emp.ID, 10)+`,"province":"ON","pay_frequency":"biweekly","pay_type":"salary","sin":"046-454-287","active":true}`,
		token, http.StatusBadRequest)

	profileList := doJSON(http.MethodGet, base+"/payroll/profiles", "", token, http.StatusOK)
	if body := profileList.Body.String(); !strings.Contains(body, `"contact_id":`+strconv.FormatInt(emp.ID, 10)) ||
		!strings.Contains(body, `"has_sin":true`) || strings.Contains(body, "046454286") || strings.Contains(body, "046-454-286") {
		t.Fatalf("profile list projection = %s", body)
	}
	profile := doJSON(http.MethodGet, base+"/payroll/profiles/"+strconv.FormatInt(emp.ID, 10), "", token, http.StatusOK)
	if body := profile.Body.String(); !strings.Contains(body, `"hire_date":"2026-01-01"`) ||
		!strings.Contains(body, `"default_hours_per_period":75`) || strings.Contains(body, "046454286") {
		t.Fatalf("profile projection = %s", body)
	}
	doJSON(http.MethodGet, base+"/payroll/profiles/999999", "", token, http.StatusNotFound)

	runRes := doJSON(http.MethodPost, base+"/payroll/pay-runs",
		`{"pay_frequency":"biweekly","period_start":"2026-03-01","period_end":"2026-03-14","pay_date":"2026-03-15","items":[{"contact_id":`+strconv.FormatInt(emp.ID, 10)+`}]}`,
		token, http.StatusCreated)
	var run ledger.PayRunResult
	if err := json.Unmarshal(runRes.Body.Bytes(), &run); err != nil || run.Status != "calculated" {
		t.Fatalf("pay run = %+v, err=%v", run, err)
	}
	runURL := base + "/payroll/pay-runs/" + strconv.FormatInt(run.ID, 10)
	doJSON(http.MethodGet, base+"/payroll/pay-runs", "", token, http.StatusOK)
	doJSON(http.MethodGet, base+"/payroll/reports/verification", "", token, http.StatusOK)

	doJSON(http.MethodPost, base+"/payroll/pay-runs/"+strconv.FormatInt(run.ID, 10)+"/actions/post",
		`{"wages_expense_account_id":9955,"employer_tax_expense_account_id":9956,"cpp_payable_account_id":9951,"ei_payable_account_id":9952,"income_tax_payable_account_id":9953,"net_pay_clearing_account_id":9954}`,
		token, http.StatusOK)

	doJSON(http.MethodPut, base+"/payroll/filing-settings",
		`{"business_number":"123456789","rp_account":"RP0001","contact_name":"Pay Owner","contact_phone":"613-555-0134","contact_email":"pay@example.test","dental_benefits_code":1}`,
		token, http.StatusNoContent)
	remitURL := base + "/payroll/remittances"
	const period = "?period_start=2026-03-01&period_end=2026-03-31"
	for _, path := range []string{"pd7a", "revenu-quebec", "workers-comp"} {
		doJSON(http.MethodGet, base+"/payroll/reports/"+path+period, "", token, http.StatusOK)
	}
	payment := doJSON(http.MethodPost, remitURL,
		`{"agency":"cra","period_start":"2026-03-01","period_end":"2026-03-31","due_date":"2026-04-15","payment_date":"2026-04-13","bank_account_id":9957}`,
		token, http.StatusCreated)
	var remittance ledger.PayrollRemittanceResult
	if err := json.Unmarshal(payment.Body.Bytes(), &remittance); err != nil || remittance.TotalCents <= 0 {
		t.Fatalf("posted remittance %+v, error %v", remittance, err)
	}
	doJSON(http.MethodGet, remitURL, "", token, http.StatusOK)
	doJSON(http.MethodPost, remitURL+"/"+strconv.FormatInt(remittance.ID, 10)+"/actions/void", "", token, http.StatusNoContent)
	t4 := base + "/payroll/reports/t4"
	const year = "?year=2026"
	doJSON(http.MethodGet, t4+".xml"+year, "", "", http.StatusUnauthorized)
	report := doJSON(http.MethodGet, t4+year, "", token, http.StatusOK)
	if strings.Contains(report.Body.String(), "046454286") {
		t.Fatal("ordinary T4 report exposed the full SIN")
	}
	doJSON(http.MethodPost, t4+"/actions/finalize"+year, "", token, http.StatusNoContent)
	t4XML := doJSON(http.MethodGet, t4+".xml"+year, "", token, http.StatusOK)
	if !strings.Contains(t4XML.Body.String(), "<sin>046454286</sin>") || t4XML.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("authorized T4 download did not contain the expected confidential field and cache control")
	}
	roe := doJSON(http.MethodGet, base+"/payroll/reports/roe.xml?contact_id="+strconv.FormatInt(emp.ID, 10)+"&last_day=2026-03-14&reason=A",
		"", token, http.StatusOK)
	if !strings.Contains(roe.Body.String(), "<AMT>3120.00</AMT>") || !strings.Contains(roe.Body.String(), "<B15A>75</B15A>") {
		t.Fatal("ROE download did not report uncapped wages and recorded hours")
	}

	issued := doJSON(http.MethodPost, runURL+"/actions/issue-cheques", `{"starting_cheque_number":100,"bank_account_id":9957}`, token, http.StatusCreated)
	var paid struct {
		Items []ledger.PayrollChequeResult `json:"items"`
	}
	if err := json.Unmarshal(issued.Body.Bytes(), &paid); err != nil || len(paid.Items) != 1 || paid.Items[0].AmountCents != run.NetCents {
		t.Fatalf("issued payroll cheque = %+v, err=%v", paid, err)
	}
	detail := doJSON(http.MethodGet, runURL, "", token, http.StatusOK)
	if err := json.Unmarshal(detail.Body.Bytes(), &run); err != nil || run.Status != "paid" {
		t.Fatalf("paid run = %+v, err=%v", run, err)
	}
	doJSON(http.MethodPost, runURL+"/actions/void", "", token, http.StatusConflict)
	doJSON(http.MethodPost, base+"/payroll/cheques/"+strconv.FormatInt(paid.Items[0].ID, 10)+"/actions/void", "", token, http.StatusNoContent)
	doJSON(http.MethodPost, runURL+"/actions/void", "", token, http.StatusOK)
	frozen := doJSON(http.MethodGet, t4+year, "", token, http.StatusOK)
	var frozenReport ledger.PayrollSlipReport
	if err := json.Unmarshal(frozen.Body.Bytes(), &frozenReport); err != nil || frozenReport.FinalizedAt == "" || len(frozenReport.Slips) != 1 {
		t.Fatalf("finalized slip disappeared after void, count %d, error %v", len(frozenReport.Slips), err)
	}
	doJSON(http.MethodPost, t4+"/actions/unlock"+year, "", token, http.StatusNoContent)
	live := doJSON(http.MethodGet, t4+year, "", token, http.StatusOK)
	var liveReport ledger.PayrollSlipReport
	if err := json.Unmarshal(live.Body.Bytes(), &liveReport); err != nil || liveReport.FinalizedAt != "" || len(liveReport.Slips) != 0 {
		t.Fatalf("live report after unlock, count %d, error %v", len(liveReport.Slips), err)
	}

	assertPayrollSINAbsentFromLogs(t, app, company.Id)

	integrity, err := ledger.CheckIntegrity(context.Background(), app, company.Id)
	if err != nil || !integrity.OK {
		t.Fatalf("integrity = %+v, err=%v", integrity, err)
	}
	auditRep, err := audit.Verify(app, company.Id)
	if err != nil || !auditRep.OK {
		t.Fatalf("audit = %+v, err=%v", auditRep, err)
	}
}

func assertPayrollSINAbsentFromLogs(t *testing.T, app *core.BaseApp, companyID string) {
	t.Helper()
	handler, ok := app.Logger().Handler().(*logger.BatchHandler)
	if !ok {
		t.Fatalf("unexpected PocketBase log handler %T", app.Logger().Handler())
	}
	if err := handler.WriteAll(context.WithValue(context.Background(), logger.BlockKey, true)); err != nil {
		t.Fatal(err)
	}
	var logs []core.Log
	if err := app.LogQuery().All(&logs); err != nil {
		t.Fatal(err)
	}
	audits, err := app.FindRecordsByFilter(audit.CollectionAuditRows, "company = {:company}", "", 0, 0, map[string]any{"company": companyID})
	if err != nil {
		t.Fatal(err)
	}
	foundActivity, foundPayrollAudit := false, false
	for _, log := range logs {
		encoded, err := json.Marshal(log)
		if err != nil {
			t.Fatal(err)
		}
		foundActivity = foundActivity || strings.Contains(string(encoded), "/payroll/profiles")
		assertNoSIN(t, string(encoded))
	}
	for _, record := range audits {
		foundPayrollAudit = foundPayrollAudit || record.GetString("action") == "payroll_profile.saved"
		assertNoSIN(t, record.GetString("payload"))
	}
	if !foundActivity || !foundPayrollAudit {
		t.Fatalf("missing payroll activity logs or audit rows (activity=%v, audit=%v)", foundActivity, foundPayrollAudit)
	}
}

func assertNoSIN(t *testing.T, payload string) {
	t.Helper()
	for _, value := range []string{"046454286", "046-454-286", "046454287", "046-454-287"} {
		if strings.Contains(payload, value) {
			t.Fatal("a payroll SIN appeared in logs or audit storage")
		}
	}
}
