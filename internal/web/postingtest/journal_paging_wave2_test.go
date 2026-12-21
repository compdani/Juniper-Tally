package postingtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/compdani/lineledger/internal/reporting"
)

// TestGeneralLedgerAndTransactionsPageInSQL proves the paged general ledger
// and transaction listing return only the requested page while their totals
// still cover every posted line in the range.
func TestGeneralLedgerAndTransactionsPageInSQL(t *testing.T) {
	env := newReportTest(t)
	account := func(id int, code, kind, subtype, normal string) string {
		return saveJournalRouteRecord(t, env.app, "accounts", map[string]any{
			"company": env.company.Id, "public_id": 700 + id, "code": code, "name": code, "type": kind,
			"subtype": subtype, "normal_balance": normal, "is_active": true,
		}).Id
	}
	bank := account(1, "1970", "asset", "bank", "debit")
	income := account(2, "4970", "income", "income", "credit")
	for i := 1; i <= 30; i++ {
		date := fmt.Sprintf("2024-02-%02d", (i-1)%28+1)
		entry := saveJournalRouteRecord(t, env.app, "journal_entries", map[string]any{
			"company": env.company.Id, "public_id": 7000 + i, "entry_no": fmt.Sprintf("PG-%02d", i),
			"entry_date": date, "memo": "Paged", "is_posted": true, "revision": 1,
		})
		for j, side := range []map[string]any{{"account": bank, "debit_cents": 100 * i}, {"account": income, "credit_cents": 100 * i}} {
			side["company"], side["public_id"], side["journal_entry"] = env.company.Id, 70000+i*10+j, entry.Id
			side["entry_date"], side["is_posted"], side["line_order"] = date, true, j+1
			saveJournalRouteRecord(t, env.app, "journal_lines", side)
		}
	}
	read := func(path string) []reporting.Table {
		t.Helper()
		var result reporting.Result
		if err := json.Unmarshal(env.get(t, path, http.StatusOK), &result); err != nil {
			t.Fatal(err)
		}
		return result.Tables
	}
	const total = float64(100 * 30 * 31 / 2)
	ledger := read("/general-ledger?start=2024-02-01&end=2024-02-29&page=2&per=25")
	if len(ledger[0].Rows) != 5 || len(ledger[1].Rows) != 10 {
		t.Fatalf("GL page 2 = %d entries / %d lines, want 5 / 10", len(ledger[0].Rows), len(ledger[1].Rows))
	}
	if ledger[0].Totals["entry_count"] != float64(30) || ledger[0].Totals["line_count"] != float64(60) ||
		ledger[0].Totals["total_debit"] != total || ledger[0].Totals["total_credit"] != total {
		t.Fatalf("GL totals = %v", ledger[0].Totals)
	}
	// The transaction listing pages at a fixed 50 lines.
	tx := read("/transactions?start=2024-02-01&end=2024-02-29&page=2")
	if len(tx[0].Rows) != 10 {
		t.Fatalf("transactions page 2 = %d rows, want 10", len(tx[0].Rows))
	}
	if tx[0].Totals["line_count"] != float64(60) || tx[0].Totals["debit"] != total || tx[0].Totals["credit"] != total {
		t.Fatalf("transaction totals = %v", tx[0].Totals)
	}
}
