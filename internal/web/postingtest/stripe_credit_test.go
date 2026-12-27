package postingtest

import (
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/web"
)

// receivable posts one receivable line for the customer, as an invoice
// (positive) or an unapplied payment (negative) does.
func (f *stripeTestEnv) receivable(t *testing.T, id, cents int64) {
	t.Helper()
	account, err := f.app.FindFirstRecordByFilter("accounts", "company = {:c} && subtype = 'accounts_receivable'", dbx.Params{"c": f.company.Id})
	if err != nil {
		t.Fatal(err)
	}
	entry := saveJournalRouteRecord(t, f.app, "journal_entries", map[string]any{
		"company": f.company.Id, "public_id": id, "entry_no": "JE-" + string(rune('A'+id%26)), "entry_date": "2026-01-01", "is_posted": true, "revision": 1,
	})
	saveJournalRouteRecord(t, f.app, "journal_lines", map[string]any{
		"company": f.company.Id, "public_id": id, "journal_entry": entry.Id, "account": account.Id, "contact": f.contact.Id,
		"entry_date": "2026-01-01", "is_posted": true, "line_order": 1, "debit_cents": max(0, cents), "credit_cents": max(0, -cents),
	})
}

func TestStripeCheckoutTakesOffUnusedCredit(t *testing.T) {
	f := stripeFixture(t, stripeTestSecret)
	first := f.invoice(t, f.contact, 12401, 6000, "2026-02-01")
	second := f.invoice(t, f.contact, 12402, 4000, "2026-03-01")
	f.receivable(t, 9001, 10000)
	f.receivable(t, 9002, -2500)
	const list = web.APIPrefix + "/portal/customer/stripe-co/invoices"
	if data := f.jsonRequest(t, "GET", list, "", f.customerToken, 200); data["payable_cents"] != float64(7500) || data["total_due_cents"] != float64(7500) {
		t.Fatalf("portal balance = %v", data)
	}
	net, err := ledger.InvoicesAfterCredit(t.Context(), f.app, f.company, f.contact.Id)
	if err != nil || net[first.Id].Due() != 3500 || net[second.Id].Due() != 4000 {
		t.Fatalf("net invoices = %v, %v", net, err)
	}
	attempt := f.checkout(t, 7500)
	f.settle(t, attempt, "usd", 7500, 0)
	f.hook(t, stripeIntentEvent("evt_credit", "acct_linked", attempt, "usd", 7500))
	f.startWorker(t)
	f.waitJob(t, "evt_credit", "completed")
	f.assertInvoice(t, first, "paid", 6000)
	f.assertInvoice(t, second, "paid", 1500)
	stripeRows(t, f.app, "SELECT COUNT(*) FROM invoices WHERE id = {:id} AND reconciled_cents = 2500", dbx.Params{"id": second.Id}, 1)
	if data := f.jsonRequest(t, "GET", list, "", f.customerToken, 200); data["payable_cents"] != float64(0) {
		t.Fatalf("still payable: %v", data)
	}
	f.request(t, "POST", "/pay/stripe-co/pay", "{}", f.customerToken, 409)
}
