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
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/audit"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/web"
	_ "github.com/compdani/lineledger/migrations"
)

func TestPayrollRoutesCalculatePostVoidAndAuthorize(t *testing.T) {
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ClearBootstrap() })
	app.Settings().Logs.MaxDays = 0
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
		`{"contact_id":`+strconv.FormatInt(emp.ID, 10)+`,"province":"ON","pay_frequency":"biweekly","pay_type":"salary","rate_cents":7800000,"vacation_rate_bps":400,"sin":"999-999-998","active":true}`,
		token, http.StatusOK)

	runRes := doJSON(http.MethodPost, base+"/payroll/pay-runs",
		`{"pay_frequency":"biweekly","period_start":"2026-03-01","period_end":"2026-03-14","pay_date":"2026-03-15","items":[{"contact_id":`+strconv.FormatInt(emp.ID, 10)+`}]}`,
		token, http.StatusCreated)
	var run ledger.PayRunResult
	if err := json.Unmarshal(runRes.Body.Bytes(), &run); err != nil || run.Status != "calculated" {
		t.Fatalf("pay run = %+v, err=%v", run, err)
	}

	doJSON(http.MethodPost, base+"/payroll/pay-runs/"+strconv.FormatInt(run.ID, 10)+"/actions/post",
		`{"wages_expense_account_id":9955,"employer_tax_expense_account_id":9956,"cpp_payable_account_id":9951,"ei_payable_account_id":9952,"income_tax_payable_account_id":9953,"net_pay_clearing_account_id":9954}`,
		token, http.StatusOK)

	doJSON(http.MethodPost, base+"/payroll/pay-runs/"+strconv.FormatInt(run.ID, 10)+"/actions/void", "", token, http.StatusOK)

	integrity, err := ledger.CheckIntegrity(context.Background(), app, company.Id)
	if err != nil || !integrity.OK {
		t.Fatalf("integrity = %+v, err=%v", integrity, err)
	}
	auditRep, err := audit.Verify(app, company.Id)
	if err != nil || !auditRep.OK {
		t.Fatalf("audit = %+v, err=%v", auditRep, err)
	}
}
