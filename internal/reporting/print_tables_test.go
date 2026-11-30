package reporting

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/compdani/lineledger/internal/ledger"
)

func printedLines(table Table) []string {
	lines := make([]string, 0, len(table.Rows))
	for _, row := range table.Rows {
		parts := []string{row.pdfStyle}
		for _, column := range table.Columns {
			if value, ok := row.Values[column.Key]; ok && value != nil {
				if cents, ok := value.(ledger.Cents); ok {
					value = DocumentMoney(int64(cents))
				}
				parts = append(parts, fmt.Sprint(value))
			}
		}
		lines = append(lines, strings.Join(parts, "|"))
	}
	return lines
}

func assertPrintedLines(t *testing.T, table Table, want ...string) {
	t.Helper()
	if got := printedLines(table); !slices.Equal(got, want) {
		t.Errorf("printed rows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func accountRow(code, name, key string, cents ledger.Cents) Row {
	return Row{Values: map[string]any{"code": code, "name": name, key: cents}}
}

func metricRow(key string, current, prior ledger.Cents) Row {
	return Row{Values: map[string]any{"metric": key, "label": metricLabel(key), "current": current, "prior": prior}}
}

func onlyTable(t *testing.T, tables []Table) Table {
	t.Helper()
	if len(tables) != 1 {
		t.Fatalf("printed %d tables, want 1", len(tables))
	}
	return tables[0]
}

func sampleIncomeStatement(prior bool) Result {
	report := Result{Key: "reports.income-statement", Tables: []Table{
		{Key: "income", Label: "Income", Rows: []Row{accountRow("4000", "Sales", "current", 10000)}},
		{Key: "cogs", Label: "Cost of Goods Sold", Rows: []Row{accountRow("5000", "Cost", "current", 4000)}},
		{Key: "expense", Label: "Expenses"},
		{Key: "expense_section_0", Label: "Overhead", Rows: []Row{accountRow("", "Rent", "current", 1000)}, Totals: map[string]any{"current": ledger.Cents(1000)}},
		{Key: "summary", Rows: []Row{
			metricRow("total_income", 10000, 8000), metricRow("total_cogs", 4000, 3000), metricRow("gross_profit", 6000, 5000),
			metricRow("total_expense", 1000, 1000), metricRow("net_income", 5000, 4000),
		}},
	}}
	if prior {
		report.Parameters.Prior = &Period{}
	}
	return report
}

func TestPrintedIncomeStatementFollowsTheBladeLayout(t *testing.T) {
	assertPrintedLines(t, onlyTable(t, reportPrintTables(sampleIncomeStatement(false))),
		"section|Income", "detail|4000 — Sales|100.00", "subtotal|Total Income|100.00",
		"section|Cost of Goods Sold", "detail|5000 — Cost|40.00", "subtotal|Total Cost of Goods Sold|40.00", "subtotal|Gross Profit|60.00",
		"section|Expenses", "subsection|Overhead", "nested|Rent|10.00", "subtotal|Total Overhead|10.00", "subtotal|Total Expenses|10.00",
		"total|Net Income|50.00")

	// A section without accounts is left out, as in the Blade.
	report := sampleIncomeStatement(false)
	report.Tables[1].Rows = nil
	if got := strings.Join(printedLines(onlyTable(t, reportPrintTables(report))), "\n"); strings.Contains(got, "Cost of Goods Sold") {
		t.Errorf("empty section printed:\n%s", got)
	}
}

func TestStatementExportComparesPeriods(t *testing.T) {
	table := onlyTable(t, reportExportTables(sampleIncomeStatement(true)))
	last := table.Rows[len(table.Rows)-1].Values
	if last["name"] != "Net Income" || last["change"] != ledger.Cents(1000) || last["change_pct"] != "25.0%" {
		t.Fatalf("net income export = %v", last)
	}
	if got := reportPercent(500, -1000); got != "150.0%" {
		t.Errorf("percent from a loss = %s", got)
	}
	if got := reportPercent(500, 0); got != "" {
		t.Errorf("percent from nothing = %s", got)
	}
}

func TestPrintedCashFlowFollowsTheBladeLayout(t *testing.T) {
	report := Result{Key: "reports.cash-flow", Tables: []Table{
		{Key: "operating", Label: "Operating activities", Rows: []Row{accountRow("1100", "Receivable", "current", -300)}},
		{Key: "investing", Label: "Investing activities"},
		{Key: "financing", Label: "Financing activities"},
		{Key: "summary", Rows: []Row{
			metricRow("net_income", 1000, 0), metricRow("total_operating", 700, 0), metricRow("total_investing", 0, 0),
			metricRow("total_financing", 0, 0), metricRow("net_change", 700, 0), metricRow("cash_beginning", 100, 0), metricRow("cash_ending", 800, 0),
		}},
	}}
	assertPrintedLines(t, onlyTable(t, reportPrintTables(report)),
		"section|Operating activities", "detail|Net Income|10.00", "detail|1100 — Receivable|-3.00", "subtotal|Net cash from operating activities|7.00",
		"section|Investing activities", "subtotal|Net cash from investing activities|0.00",
		"section|Financing activities", "subtotal|Net cash from financing activities|0.00",
		"subtotal|Net change in cash|7.00", "|Cash at beginning of period|1.00", "total|Cash at end of period|8.00")
}

func balanceSheet(equity ledger.Cents, sectioned bool) Result {
	total := func(cents ledger.Cents) map[string]any { return map[string]any{"balance_cents": cents} }
	equityTable := Table{Key: "equity", Label: "Equity", Rows: []Row{accountRow("3000", "Capital", "balance_cents", 1000)}, Totals: total(equity)}
	if sectioned {
		equityTable.Key, equityTable.Label = "equity_section_0", "Owners"
	}
	return Result{Key: "reports.balance-sheet", Tables: []Table{
		{Key: "assets", Label: "Assets", Rows: []Row{accountRow("1000", "Bank", "balance_cents", 5000)}, Totals: total(5000)},
		{Key: "liabilities", Label: "Liabilities", Totals: total(0)},
		equityTable,
		{Key: "summary", Rows: []Row{{Values: map[string]any{"value_cents": ledger.Cents(4000)}}}},
	}}
}

func TestPrintedBalanceSheetFollowsTheBladeLayout(t *testing.T) {
	check := func(name string, report Result, equity ...string) {
		t.Run(name, func(t *testing.T) {
			tables := reportPrintTables(report)
			if len(tables) != 4 {
				t.Fatalf("printed %d tables, want 4", len(tables))
			}
			assertPrintedLines(t, tables[0], "detail|1000 — Bank|50.00", "total|Total Assets|50.00")
			assertPrintedLines(t, tables[1], "empty|No accounts.", "total|Total Liabilities|0.00")
			assertPrintedLines(t, tables[2], equity...)
		})
	}
	// The unsplit equity total already carries net income; a section total does not.
	plain := balanceSheet(5000, false)
	check("plain", plain, "detail|3000 — Capital|10.00", "detail|Net income (YTD)|40.00", "total|Total Equity|50.00")
	sectioned := balanceSheet(1000, true)
	check("sectioned", sectioned, "subsection|Owners", "nested|3000 — Capital|10.00", "subtotal|Total Owners|10.00",
		"detail|Net income (YTD)|40.00", "total|Total Equity|50.00")
	for _, report := range []Result{plain, sectioned} {
		assertPrintedLines(t, reportPrintTables(report)[3], "total|Total Liabilities & Equity|50.00")
	}

	prior := balanceSheet(5000, false)
	prior.Parameters.Prior = &Period{}
	prior.Tables = append(prior.Tables, Table{Key: "prior_assets", Label: "Prior Assets", Rows: []Row{
		accountRow("1000", "Bank", "balance_cents", 700), accountRow("1010", "Closed bank", "balance_cents", 200),
	}, Totals: map[string]any{"balance_cents": ledger.Cents(900)}})
	assertPrintedLines(t, reportPrintTables(prior)[0],
		"detail|1000 — Bank|50.00|7.00", "detail|1010 — Closed bank|0.00|2.00", "total|Total Assets|50.00|9.00")
}

func TestPrintedListsFollowTheBladeLayouts(t *testing.T) {
	labels := func(table Table) string {
		var out []string
		for _, column := range table.Columns {
			out = append(out, column.Label)
		}
		return strings.Join(out, "|")
	}
	open := onlyTable(t, reportPrintTables(Result{Key: "reports.open-bills", Tables: []Table{{
		Columns: []Column{{"type", "Type", Text}, {"bill_no", "Number", Text}, {"name", "Name", Text}, {"due_date", "Due date", Date}, {"days_overdue", "Days", Text}},
		Rows:    []Row{{Values: map[string]any{"type": "bill", "bill_no": "B1", "name": "Acme", "due_date": "2026-05-01", "days_overdue": 3}}},
		Totals:  map[string]any{"balance": ledger.Cents(500)},
	}}}))
	if labels(open) != "Bill|Vendor|Due" || open.Totals["bill_no"] != "1 open bills" {
		t.Errorf("open bills: %s %v", labels(open), open.Totals)
	}
	assertPrintedLines(t, open, "|B1|Acme|2026-05-01 (3d)")

	aging := Result{Key: "reports.ap-aging", Parameters: Parameters{View: "detail"}, Tables: []Table{
		{Key: "current", Label: "Current", Columns: []Column{{"doc_no", "Number", Text}, {"name", "Name", Text}, {"balance", "Balance", Cents}},
			Rows: []Row{{Values: map[string]any{"doc_no": "B1", "name": "Acme", "balance": ledger.Cents(500)}}}, Totals: map[string]any{"subtotal": ledger.Cents(500)}},
		{Key: "adjustments", Label: "Adjustments", Rows: []Row{{Values: map[string]any{"name": "Acme", "amount": ledger.Cents(-200)}}},
			Totals: map[string]any{"subtotal": ledger.Cents(-200), "grand_total": ledger.Cents(300)}},
	}}
	detail := onlyTable(t, reportPrintTables(aging))
	assertPrintedLines(t, detail, "section|Current", "|B1|Acme|5.00", "subtotal|Total Current|5.00",
		"section|Adjustments (credits, unapplied payments & ledger entries)", "|—|Acme|-2.00", "subtotal|Total adjustments|-2.00")
	if labels(detail) != "Bill #|Vendor|Balance" || detail.Totals["balance"] != ledger.Cents(300) {
		t.Errorf("aging: %s %v", labels(detail), detail.Totals)
	}

	statement := onlyTable(t, reportPrintTables(Result{Key: "reports.contact-statement", Tables: []Table{{
		Columns: []Column{{"date", "Date", Date}, {"running", "Balance", Cents}},
		Totals:  map[string]any{"opening": ledger.Cents(100), "closing": ledger.Cents(100)},
	}}}))
	assertPrintedLines(t, statement, "|Opening balance|1.00", "empty|No transactions in this range.")
	if statement.Totals["date"] != "Closing balance" || statement.Totals["running"] != ledger.Cents(100) {
		t.Errorf("statement closing = %v", statement.Totals)
	}

	form := onlyTable(t, reportPrintTables(Result{Key: "reports.form-1099", Tables: []Table{{
		Columns: []Column{{"name", "Vendor", Text}, {"tax_number", "Tax ID", Text}, {"meets_threshold", "Meets", Text}},
		Rows:    []Row{{Values: map[string]any{"name": "Small", "meets_threshold": false}}, {Values: map[string]any{"name": "Big", "tax_number": "12-3", "meets_threshold": true}}},
		Totals:  map[string]any{"threshold_cents": ledger.Cents(60000)},
	}}}))
	assertPrintedLines(t, form, "|Small (below $600.00)|—", "|Big|12-3")

	trial := onlyTable(t, reportPrintTables(Result{Key: "report-groups.trial-balance", Tables: []Table{
		{Label: "One Co", Rows: []Row{accountRow("1000", "Bank", "debit", 500)}, Totals: map[string]any{"debit": ledger.Cents(500)}},
		{Totals: map[string]any{"debit": ledger.Cents(500)}},
	}}))
	assertPrintedLines(t, trial, "section|One Co", "detail|1000 — Bank|5.00", "subtotal|Subtotal|5.00")
	if trial.Totals["label"] != "Total" {
		t.Errorf("trial total = %v", trial.Totals)
	}
}

func TestPrintedStatementMoney(t *testing.T) {
	for _, test := range []struct {
		cents              int64
		units, style, want string
	}{
		{123456, "", "", "$1,234.56"}, {-123456, "", "", "-$1,234.56"}, {-123456, "", "paren", "($1,234.56)"},
		{150, "whole", "", "$2"}, {149, "whole", "", "$1"}, {-150, "whole", "", "-$2"}, {-149, "whole", "", "-$1"}, {-30, "whole", "paren", "$0"},
		{123456789, "thousands", "", "$1,235"}, {-123456789, "thousands", "paren", "($1,235)"},
	} {
		if got := pdfReportMoney(exportAmount(test.cents), Parameters{NumberUnits: test.units, NegativeStyle: test.style}, "$"); got != test.want {
			t.Errorf("%d %s %s = %s, want %s", test.cents, test.units, test.style, got, test.want)
		}
	}
	if got := metricLabel("prior_net_income"); got != "Prior Net Income" {
		t.Errorf("prior metric label = %s", got)
	}
}
