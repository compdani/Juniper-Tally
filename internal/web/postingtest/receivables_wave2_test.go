package postingtest

import (
	"encoding/json"
	"net/http"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/reporting"
)

// TestOpenInvoicesAsOfAndHomeCurrency proves a historical open-invoices report
// counts only payments dated on or before its date (so a now-paid invoice is
// still open then) and restates a foreign invoice in home currency.
func TestOpenInvoicesAsOfAndHomeCurrency(t *testing.T) {
	env := newReportTest(t)
	ids := make(map[string]int)
	save := func(collection string, fields map[string]any) *core.Record {
		t.Helper()
		ids[collection]++
		fields["company"], fields["public_id"] = env.company.Id, 800+ids[collection]
		return saveJournalRouteRecord(t, env.app, collection, fields)
	}
	bank := save("accounts", map[string]any{"code": "1980", "name": "AsOf bank", "type": "asset", "subtype": "bank",
		"normal_balance": "debit", "is_active": true})
	customer := save("contacts", map[string]any{"display_name": "AsOf customer", "is_customer": true}).Id
	paid := save("invoices", map[string]any{"contact": customer, "invoice_no": "ASOF-1", "invoice_date": "2026-01-01",
		"due_date": "2026-01-31", "status": "paid", "total_cents": 1000, "amount_paid_cents": 1000})
	receipt := save("customer_receipts", map[string]any{"contact": customer, "receipt_no": "ASOF-R1", "receipt_date": "2026-02-10",
		"deposit_to_account": bank.Id, "status": "posted", "amount_cents": 1000})
	save("receipt_applications", map[string]any{"customer_receipt": receipt.Id, "invoice": paid.Id, "amount_cents": 1000})
	save("invoices", map[string]any{"contact": customer, "invoice_no": "ASOF-EUR", "invoice_date": "2026-01-05",
		"due_date": "2026-01-31", "status": "posted", "total_cents": 1000, "currency_code": "EUR", "fx_rate": "1.5"})

	read := func(asOf string) reporting.Table {
		t.Helper()
		var result reporting.Result
		if err := json.Unmarshal(env.get(t, "/open-invoices?as_of="+asOf, http.StatusOK), &result); err != nil {
			t.Fatal(err)
		}
		return result.Tables[0]
	}
	balances := func(table reporting.Table) map[string]float64 {
		out := map[string]float64{}
		for _, row := range table.Rows {
			if no, ok := row.Values["invoice_no"].(string); ok && no != "" {
				out[no], _ = row.Values["balance"].(float64)
			}
		}
		return out
	}
	before := balances(read("2026-01-31"))
	if before["ASOF-1"] != 1000 {
		t.Fatalf("paid-later invoice on 2026-01-31 = %v, want open 1000 (%v)", before["ASOF-1"], before)
	}
	if before["ASOF-EUR"] != 1500 {
		t.Fatalf("EUR invoice balance = %v, want 1500 home cents (%v)", before["ASOF-EUR"], before)
	}
	after := balances(read("2026-02-28"))
	if _, open := after["ASOF-1"]; open {
		t.Fatalf("invoice paid on 2026-02-10 still open on 2026-02-28: %v", after)
	}
}
