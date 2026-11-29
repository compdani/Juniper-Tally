package postingtest

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/reporting"
	"github.com/compdani/lineledger/internal/web"
	"github.com/xuri/excelize/v2"
)

func TestStaffReportExportsReuseFiltersAndAccess(t *testing.T) {
	env := newReportTest(t)
	replayReportJournal(t, env)
	period := "?start=2023-01-01&end=2025-12-31&page=2&per=25"
	csvBody := env.get(t, "/general-ledger/export/csv"+period, http.StatusOK)
	csvReader := csv.NewReader(bytes.NewReader(csvBody))
	csvReader.FieldsPerRecord = -1
	rows, err := csvReader.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) < 25 || !strings.Contains(string(csvBody), "JE-000001") {
		t.Fatalf("general ledger export still paginated: %d records", len(rows))
	}
	xlsx := env.get(t, "/general-ledger/export/xlsx"+period, http.StatusOK)
	workbook, err := excelize.OpenReader(bytes.NewReader(xlsx))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	if len(workbook.GetSheetList()) < 2 {
		t.Fatalf("general ledger sections missing: %v", workbook.GetSheetList())
	}
	env.get(t, "/inventory-valuation/export/xlsx?as_of=2025-12-31", http.StatusOK)
	env.get(t, "/trial-balance/export/csv?as_of=2025-12-31", http.StatusOK)
	env.get(t, "/balance-sheet/export/xlsx?as_of=2025-12-31&compare=prior_year", http.StatusOK)
	env.get(t, "/1099-summary/export/pdf?year=2026", http.StatusBadRequest)
	env.member.Set("active", false)
	if err := env.app.Save(env.member); err != nil {
		t.Fatal(err)
	}
	env.get(t, "/general-ledger/export/csv"+period, http.StatusNotFound)
	env.get(t, "/balance-sheet/export/xlsx?as_of=2025-12-31", http.StatusNotFound)
}

func TestStaffReportExportsPreserveAmountsAndText(t *testing.T) {
	env := newReportTest(t)
	saveJournalRouteRecord(t, env.app, ledger.CollectionContacts, map[string]any{
		"company": env.company.Id, "public_id": 1, "display_name": "=1+1", "is_vendor": true, "is_active": true,
	})
	csvBody := env.get(t, "/vendor-contact-list/export/csv", http.StatusOK)
	if !strings.Contains(string(csvBody), "'=1+1") || !strings.Contains(string(csvBody), "0.00") {
		t.Fatalf("CSV formula protection or cents missing: %s", csvBody)
	}
	xlsx := env.get(t, "/vendor-contact-list/export/xlsx", http.StatusOK)
	workbook, err := excelize.OpenReader(bytes.NewReader(xlsx))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	sheet := workbook.GetSheetList()[0]
	rows, err := workbook.GetRows(sheet)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) < 2 || rows[1][0] != "=1+1" || !strings.Contains(strings.Join(rows[1], ","), "0.00") {
		t.Fatalf("XLSX changed vendor row: %v", rows)
	}
	formula, err := workbook.GetCellFormula(sheet, "A2")
	if err != nil || formula != "" {
		t.Fatalf("XLSX stored formula %q, err=%v", formula, err)
	}
}

func TestStaffReportExportsCarryHandComputedMoney(t *testing.T) {
	env := newReportTest(t)
	replayReportJournal(t, env)
	// 2025 Sales (4000): 50,000 + 52,500 + 55,000 + 57,500 cents = 215,000
	// cents; Advertising (6000) is 61,000 cents, so net income is 154,000.
	csvBody := env.get(t, "/income-statement/export/csv?start=2025-01-01&end=2025-12-31", http.StatusOK)
	if !strings.Contains(string(csvBody), "Sales") || !strings.Contains(string(csvBody), "2150.00") {
		t.Fatalf("income CSV lacks the hand-computed 2,150.00: %s", csvBody)
	}
	xlsx := env.get(t, "/income-statement/export/xlsx?start=2025-01-01&end=2025-12-31", http.StatusOK)
	workbook, err := excelize.OpenReader(bytes.NewReader(xlsx))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	found := false
	for _, sheet := range workbook.GetSheetList() {
		rows, err := workbook.GetRows(sheet)
		if err != nil {
			t.Fatal(err)
		}
		for _, cells := range rows {
			if slices.Contains(cells, "2,150.00") {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("income XLSX lacks the hand-computed 2,150.00")
	}
}

func TestStaffReportPrintUsesFiltersAndLiveAccess(t *testing.T) {
	env := newReportTest(t)
	replayReportJournal(t, env)
	const path = "/reports/print/reports.income-statement?range=custom&start=2025-03-01&end=2025-03-31"
	req := httptest.NewRequest(http.MethodGet, web.APIPrefix+"/companies/report-fixture"+path, nil)
	req.Header.Set("Authorization", "Bearer "+env.token)
	res := httptest.NewRecorder()
	env.handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK || res.Header().Get("Content-Type") != "application/pdf" ||
		!strings.HasPrefix(res.Header().Get("Content-Disposition"), "inline;") ||
		!strings.Contains(res.Header().Get("Content-Disposition"), "income-statement-2025-03-01-2025-03-31.pdf") ||
		res.Header().Get("Cache-Control") != "no-store" || !bytes.HasPrefix(res.Body.Bytes(), []byte("%PDF")) {
		t.Fatalf("print response: status %d, headers %v", res.Code, res.Header())
	}
	env.get(t, "/print/reports.general-ledger", http.StatusNotFound)
	env.get(t, "/print/reports.membership-roster", http.StatusForbidden)
	env.get(t, "/print/reports.nonexistent", http.StatusNotFound)
	env.member.Set("active", false)
	if err := env.app.Save(env.member); err != nil {
		t.Fatal(err)
	}
	env.getCompany(t, path, http.StatusNotFound)
	env.token = ""
	env.getCompany(t, path, http.StatusUnauthorized)
}

func TestStaffReportViewerProjectsLegacyAndDetailReports(t *testing.T) {
	env := newReportTest(t)
	replayReportJournal(t, env)
	env.get(t, "/view/reports.sales-by-rep-detail/definition", http.StatusOK)
	env.get(t, "/view/reports.sales-by-rep-detail", http.StatusNotFound)
	env.get(t, "/view/reports.inventory-movement/definition", http.StatusOK)
	env.get(t, "/view/reports.missing/definition", http.StatusNotFound)
	var result reporting.Result
	if err := json.Unmarshal(env.get(t, "/view/reports.balance-sheet?as_of=2025-12-31", http.StatusOK), &result); err != nil {
		t.Fatal(err)
	}
	if result.Parameters.AsOf != "2025-12-31" || len(result.Tables) == 0 || result.Tables[0].Key != "assets" {
		t.Fatalf("legacy endpoint did not use the tabular projection: %+v", result)
	}
	env.get(t, "/view/reports.balance-sheet/export/xlsx?as_of=2025-12-31", http.StatusOK)
	env.get(t, "/view/reports.statement-of-operations/definition", http.StatusForbidden)
}
