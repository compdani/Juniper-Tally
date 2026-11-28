package postingtest

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/reporting"
	"github.com/compdani/lineledger/internal/web"
)

func (env reportTest) request(t *testing.T, method, path string, input any, want int, target any) []byte {
	t.Helper()
	var body []byte
	if input != nil {
		var err error
		body, err = json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, web.APIPrefix+path, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+env.token)
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res := httptest.NewRecorder()
	env.handler.ServeHTTP(res, req)
	if res.Code != want {
		t.Fatalf("%s %s: got %d want %d: %s", method, path, res.Code, want, res.Body)
	}
	if target != nil {
		if err := json.Unmarshal(res.Body.Bytes(), target); err != nil {
			t.Fatal(err)
		}
	}
	return res.Body.Bytes()
}

func TestStaffSavedReportsRecheckAccess(t *testing.T) {
	env := newReportTest(t)
	const base = "/companies/report-fixture/reports"
	create := func(path string, input any) string {
		t.Helper()
		var item struct{ ID string }
		env.request(t, http.MethodPost, base+path, input, http.StatusCreated, &item)
		if item.ID == "" {
			t.Fatal("missing saved report ID")
		}
		return item.ID
	}
	group := create("/memorized-groups", map[string]any{"name": "Monthly books"})
	saved := create("/memorized", map[string]any{"name": "Time sheet", "group": group,
		"report_key": "payroll.reports.register", "settings": map[string][]string{"from": {"2025-06-01"}, "to": {"2025-06-30"}},
	})
	pkg := create("/management", map[string]any{"name": "Owner pack", "settings": map[string]any{
		"period_preset": "last_month", "items": []map[string]any{{"report_key": "payroll.reports.register"}},
	}})
	favorite := create("/favorites", map[string]any{"report_key": "reports.cash-flow"})
	env.request(t, http.MethodPost, base+"/favorites", map[string]any{"report_key": "reports.cash-flow"}, http.StatusOK, nil)
	if body := env.get(t, "/favorites", http.StatusOK); strings.Count(string(body), favorite) != 1 {
		t.Fatalf("favorite was duplicated: %s", body)
	}
	var result reporting.Result
	env.getCompany(t, "/reports/memorized/"+saved+"/run", http.StatusOK)
	runGroup := base + "/memorized-groups/" + group + "/run"
	runPackage := base + "/management/" + pkg + "/run"
	env.request(t, http.MethodGet, base+"/memorized/"+saved+"/run", nil, http.StatusOK, &result)
	if result.Parameters.Start != "2025-06-01" || result.Parameters.End != "2025-06-30" {
		t.Fatalf("memorized period differs: %+v", result.Parameters)
	}
	env.request(t, http.MethodGet, runGroup, nil, http.StatusOK, nil)
	env.request(t, http.MethodGet, runPackage, nil, http.StatusOK, nil)
	env.member.Set("role", auth.RoleCustom)
	env.member.Set("sections", []string{string(auth.SectionReports)})
	if err := env.app.Save(env.member); err != nil {
		t.Fatal(err)
	}
	env.request(t, http.MethodGet, base+"/memorized/"+saved+"/run", nil, http.StatusForbidden, nil)
	env.request(t, http.MethodGet, runGroup, nil, http.StatusForbidden, nil)
	env.request(t, http.MethodGet, runPackage, nil, http.StatusForbidden, nil)
	env.request(t, http.MethodDelete, base+"/memorized-groups/"+group, nil, http.StatusNoContent, nil)
	if body := env.get(t, "/memorized/"+saved, http.StatusOK); strings.Contains(string(body), group) {
		t.Fatalf("deleted group still linked: %s", body)
	}
}

func TestStaffCombinedReportsRecheckEveryCompany(t *testing.T) {
	env := newReportTest(t)
	other := saveJournalRouteRecord(t, env.app, "companies", map[string]any{
		"name": "Other US company", "slug": "other-report-fixture", "active": true, "address_country": "US",
		"currency_code": "CAD", "fiscal_year_start_month": 1, "setup_completed_at": time.Now().UTC(),
	})
	user := env.member.GetString("user")
	member := saveJournalRouteRecord(t, env.app, "company_members", map[string]any{
		"company": other.Id, "user": user, "role": string(auth.RoleOwner), "active": true,
	})
	viewer := saveJournalRouteRecord(t, env.app, "users", map[string]any{
		"name": "Shared Group Viewer", "email": "shared-groups@example.test", "password": "Example!12345",
		"verified": true, "active": true,
	})
	viewerToken, err := viewer.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	for _, company := range []string{env.company.Id, other.Id} {
		saveJournalRouteRecord(t, env.app, "company_members", map[string]any{
			"company": company, "user": viewer.Id, "role": string(auth.RoleCustom), "sections": []string{"reports"}, "active": true,
		})
	}
	for _, doc := range access.New().Options().RequiredLegalDocs {
		saveJournalRouteRecord(t, env.app, "legal_acceptances", map[string]any{
			"user": viewer.Id, "document_key": doc.Key, "version": doc.Version, "accepted_at": time.Now().UTC(),
		})
	}
	for i, company := range []string{env.company.Id, other.Id} {
		bank := saveJournalRouteRecord(t, env.app, ledger.CollectionAccounts, map[string]any{
			"company": company, "public_id": 100 + i*10, "code": "1000", "name": "Cash", "type": "asset",
			"subtype": "bank", "normal_balance": "debit", "is_active": true,
		})
		income := saveJournalRouteRecord(t, env.app, ledger.CollectionAccounts, map[string]any{
			"company": company, "public_id": 101 + i*10, "code": "4000", "name": "Sales", "type": "income",
			"subtype": "income", "normal_balance": "credit", "is_active": true,
		})
		journal := saveJournalRouteRecord(t, env.app, ledger.CollectionJournalEntries, map[string]any{
			"company": company, "public_id": i + 1, "entry_no": "SALE", "entry_date": "2026-02-01", "is_posted": true, "revision": 1,
		})
		for n, line := range []struct {
			account       string
			debit, credit int
		}{
			{bank.Id, 123 + i*33, 0}, {income.Id, 0, 123 + i*33},
		} {
			saveJournalRouteRecord(t, env.app, ledger.CollectionJournalLines, map[string]any{
				"company": company, "public_id": 100 + i*10 + n, "journal_entry": journal.Id, "account": line.account,
				"entry_date": "2026-02-01", "is_posted": true, "debit_cents": line.debit, "credit_cents": line.credit,
			})
		}
	}
	const settings = "/settings/report-groups"
	input := map[string]any{"name": "Combined", "companies": []string{env.company.Id, other.Id}}
	var group struct{ ID string }
	env.request(t, http.MethodPost, settings, input, http.StatusCreated, &group)
	shared := env
	shared.token = viewerToken
	shared.request(t, http.MethodGet, settings, nil, http.StatusOK, nil)
	shared.request(t, http.MethodPut, settings+"/"+group.ID+"/edit", input, http.StatusNotFound, nil)
	base := "/report-groups/" + group.ID
	expenseSections := []reporting.CombinedSection{{Name: "Product sales", Bucket: "income", Lines: []int{1}}}
	env.request(t, http.MethodPut, base+"/income-statement/sections", expenseSections, http.StatusOK, nil)
	var result reporting.Result
	dateRange := "?start=2026-01-01&end=2026-12-31"
	shared.request(t, http.MethodGet, base+"/income-statement"+dateRange, nil, http.StatusOK, &result)
	if first := result.Tables[0]; first.Label != "Product sales" || first.Rows[0].Values["total"] != float64(279) {
		t.Fatalf("combined income differs: %+v", first)
	}
	for _, report := range []struct{ key, rangeQuery, metric string }{
		{"balance-sheet", "?as_of=2026-12-31", "total_le"},
		{"cash-flow", dateRange, "cash_ending"},
		{"trial-balance", "?as_of=2026-12-31", ""},
	} {
		env.request(t, http.MethodGet, base+"/"+report.key+report.rangeQuery, nil, http.StatusOK, &result)
		summary := result.Tables[len(result.Tables)-1]
		var got any
		if report.metric == "" {
			got = summary.Totals["debit"]
		} else {
			for _, row := range summary.Rows {
				if row.Values["name"] == report.metric {
					got = row.Values["total"]
				}
			}
		}
		if got != float64(279) {
			t.Fatalf("%s: got %v, want 279 cents", report.key, got)
		}
	}
	member.Set("active", false)
	if err := env.app.Save(member); err != nil {
		t.Fatal(err)
	}
	env.request(t, http.MethodGet, base+"/income-statement"+dateRange, nil, http.StatusNotFound, nil)
	env.request(t, http.MethodPut, settings+"/"+group.ID+"/edit", input, http.StatusNotFound, nil)
	if body := env.request(t, http.MethodGet, settings, nil, http.StatusOK, nil); strings.Contains(string(body), group.ID) {
		t.Fatalf("revoked group visible in catalog: %s", body)
	}
	env.request(t, http.MethodDelete, settings+"/"+group.ID, nil, http.StatusNoContent, nil)
}

func TestStaffStatementSectionsPreserveTotals(t *testing.T) {
	env := newReportTest(t)
	accounts := replayReportJournal(t, env)
	base := "/companies/report-fixture/reports"
	income := []reporting.StatementSection{{Name: "Trading revenue", Anchor: "income", Accounts: []int64{accounts["4000"]}}}
	env.request(t, http.MethodPut, base+"/income-statement/sections", income, http.StatusOK, nil)
	env.request(t, http.MethodGet, base+"/income-statement/sections", nil, http.StatusOK, nil)
	env.request(t, http.MethodPut, base+"/cash-flow/sections", income, http.StatusBadRequest, nil)
	env.request(t, http.MethodPut, base+"/income-statement/sections", append(income, income[0]), http.StatusBadRequest, nil)
	cash := []reporting.StatementSection{{Name: "Payment clearing", Anchor: "operating", Accounts: []int64{accounts["1100"]}}}
	env.request(t, http.MethodPut, base+"/cash-flow/sections", cash, http.StatusOK, nil)
	balance := []reporting.StatementSection{{Name: "Cash accounts", Anchor: "bank", Accounts: []int64{accounts["1000"]}}}
	env.request(t, http.MethodPut, base+"/balance-sheet/sections", balance, http.StatusOK, nil)
	var result reporting.Result
	path := "/income-statement?start=2025-01-01&end=2025-12-31"
	if err := json.Unmarshal(env.get(t, path, http.StatusOK), &result); err != nil {
		t.Fatal(err)
	}
	if first := result.Tables[0]; first.Label != "Trading revenue" || first.Totals["current"] != float64(215000) {
		t.Fatalf("wrong subtotal: %+v", first)
	}
	last := result.Tables[len(result.Tables)-1]
	if last.Rows[0].Values["metric"] != "total_income" || last.Rows[0].Values["current"] != float64(215000) {
		t.Fatalf("grouping changed total: %+v", last)
	}
	env.get(t, "/balance-sheet/export/xlsx?as_of=2025-12-31", http.StatusOK)
}
