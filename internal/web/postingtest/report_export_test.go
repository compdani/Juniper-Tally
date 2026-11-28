package postingtest

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strings"
	"testing"

	"github.com/compdani/lineledger/internal/ledger"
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
