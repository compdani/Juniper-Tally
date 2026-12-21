package postingtest

import (
	"encoding/json"
	"net/http"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/reporting"
)

// TestCashBasisDiscountsNonRecoverableTaxAndCreditMemoRefunds proves the cash
// income statement nets an invoice's document discount against Sales
// Discounts, expenses a paid bill's non-recoverable tax, drops the accrual
// credit memo journal, and reverses income only when the memo is refunded.
func TestCashBasisDiscountsNonRecoverableTaxAndCreditMemoRefunds(t *testing.T) {
	env := newReportTest(t)
	ids := make(map[string]int)
	save := func(collection string, fields map[string]any) *core.Record {
		t.Helper()
		ids[collection]++
		fields["company"], fields["public_id"] = env.company.Id, 900+ids[collection]
		return saveJournalRouteRecord(t, env.app, collection, fields)
	}
	account := func(code, name, kind, subtype, normal string) *core.Record {
		return save("accounts", map[string]any{"code": code, "name": name, "type": kind, "subtype": subtype,
			"normal_balance": normal, "is_active": true})
	}
	bank := account("1990", "Cash test", "asset", "bank", "debit")
	sales := account("4990", "Cash sales", "income", "income", "credit")
	account("4991", "Sales Discounts", "income", "income", "credit")
	office := account("6990", "Cash office", "expense", "expense", "debit")
	customer := save("contacts", map[string]any{"display_name": "Cash customer", "is_customer": true}).Id
	vendor := save("contacts", map[string]any{"display_name": "Cash vendor", "is_vendor": true}).Id

	invoice := save("invoices", map[string]any{"contact": customer, "invoice_no": "CB-1", "invoice_date": "2026-03-01",
		"due_date": "2026-03-01", "status": "paid", "subtotal_cents": 1000, "document_discount_cents": 100, "total_cents": 900})
	save("invoice_lines", map[string]any{"invoice": invoice.Id, "account": sales.Id, "line_order": 1, "quantity": "1",
		"unit_price_cents": 1000, "line_subtotal_cents": 1000, "line_total_cents": 1000})
	receipt := save("customer_receipts", map[string]any{"contact": customer, "receipt_no": "CR-1", "receipt_date": "2026-03-05",
		"deposit_to_account": bank.Id, "status": "posted", "amount_cents": 900})
	save("receipt_applications", map[string]any{"customer_receipt": receipt.Id, "invoice": invoice.Id, "amount_cents": 900})

	memo := save("credit_memos", map[string]any{"contact": customer, "credit_memo_no": "CM-1", "credit_memo_date": "2026-03-10",
		"status": "posted", "subtotal_cents": 200, "total_cents": 200})
	save("credit_memo_lines", map[string]any{"credit_memo": memo.Id, "account": sales.Id, "line_order": 1, "quantity": "1",
		"unit_price_cents": 200, "line_subtotal_cents": 200, "line_total_cents": 200})
	entry := save("journal_entries", map[string]any{"entry_no": "CM-JE", "entry_date": "2026-03-10", "is_posted": true,
		"memo": "Credit memo", "revision": 1, "source_kind": "credit_memo"})
	save("journal_lines", map[string]any{"journal_entry": entry.Id, "account": sales.Id, "entry_date": "2026-03-10",
		"debit_cents": 200, "is_posted": true, "line_order": 1})
	save("cheques", map[string]any{"payee_contact": customer, "bank_account": bank.Id, "cheque_no": "R-1", "cheque_date": "2026-03-12",
		"status": "posted", "amount_cents": 150, "credit_memo": memo.Id})

	agency := save("tax_agencies", map[string]any{"name": "Cash agency", "liability_account": bank.Id, "is_active": true})
	tax := save("tax_codes", map[string]any{"code": "NR", "name": "Non-recoverable", "rate": "10", "applies_to": "purchase_only", "tax_agency": agency.Id,
		"is_recoverable": false, "is_active": true})
	bill := save("bills", map[string]any{"contact": vendor, "bill_type": "vendor", "bill_no": "CB-B1", "bill_date": "2026-03-01",
		"due_date": "2026-03-01", "status": "paid", "subtotal_cents": 1000, "tax_cents": 100, "total_cents": 1100})
	save("bill_lines", map[string]any{"bill": bill.Id, "account": office.Id, "line_order": 1, "quantity": "1", "tax_code": tax.Id,
		"unit_price_cents": 1000, "line_subtotal_cents": 1000, "line_tax_cents": 100, "line_total_cents": 1100})
	payment := save("bill_payments", map[string]any{"contact": vendor, "payment_type": "vendor", "payment_no": "CB-P1",
		"payment_date": "2026-03-06", "paid_from_account": bank.Id, "status": "posted", "amount_cents": 1100})
	save("bill_payment_applications", map[string]any{"bill_payment": payment.Id, "bill": bill.Id, "amount_cents": 1100})

	var result reporting.Result
	if err := json.Unmarshal(env.get(t, "/income-statement?basis=cash&start=2026-03-01&end=2026-03-31", http.StatusOK), &result); err != nil {
		t.Fatal(err)
	}
	got := map[string]any{}
	for _, table := range result.Tables {
		for _, row := range table.Rows {
			if name, ok := row.Values["name"].(string); ok {
				got[name] = row.Values["current"]
			}
		}
	}
	want := map[string]float64{"Cash sales": 850, "Sales Discounts": -100, "Cash office": 1100}
	for name, cents := range want {
		if value, ok := got[name].(float64); !ok || value != cents {
			t.Fatalf("%s = %v, want %v (rows %v)", name, got[name], cents, got)
		}
	}
}
