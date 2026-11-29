package apiv1

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"github.com/compdani/lineledger/internal/ledger"
)

// TestTaxReturnPaymentV1DirectionAccountsAndBounds proves the API v1 payment
// form rules match Laravel's Store/UpdateTaxReturnPaymentRequest and
// TaxReturnPaymentPoster: the direction drives the total, penalty and
// commission are outgoing-only, the component accounts are required when their
// amount is set, and a non-bank bank account is refused.
func TestTaxReturnPaymentV1DirectionAccountsAndBounds(t *testing.T) {
	a := newAPITest(t)
	payments := a.issue(a.path, a.token, `["tax-return-payments:write","tax-return-payments:read"]`)
	bank := a.bankRecAccount(a.company.Id, 1010, "1010", "Bank", "asset", "bank", "debit", "")
	interestIncome := a.bankRecAccount(a.company.Id, 4500, "4500", "Interest income", "income", "other_income", "credit", "")
	penalty := a.bankRecAccount(a.company.Id, 6501, "6501", "Penalties", "expense", "expense", "debit", "")
	interest := a.bankRecAccount(a.company.Id, 6502, "6502", "Interest expense", "expense", "expense", "debit", "")
	commission := a.bankRecAccount(a.company.Id, 6503, "6503", "Filing fees", "expense", "expense", "debit", "")
	liability := a.bankRecAccount(a.company.Id, 2200, "2200", "Tax payable", "liability", "tax_payable", "credit", "")
	agency := a.save("tax_agencies", map[string]any{
		"public_id": 1, "company": a.company.Id, "name": "State Revenue",
		"liability_account": liability.Id, "is_active": true,
	})
	returned := a.save("tax_returns", map[string]any{
		"public_id": 1, "company": a.company.Id, "tax_return_no": "TR-V1-PAY",
		"tax_agency": agency.Id, "period_start": "2026-05-01", "period_end": "2026-05-31",
		"status": "filed", "net_cents": -250,
		"filed_at": time.Now().UTC(),
	})
	base := fmt.Sprintf(`"tax_return_id":%d,"payment_date":"2026-06-03"`, returned.GetInt64("public_id"))
	path := "/api/v1/tax-return-payments"

	refused := map[string]string{
		"incoming penalty":             fmt.Sprintf(`{%s,"direction":"incoming","bank_account_id":1010,"net_amount_cents":250,"penalty_cents":100,"penalty_account_id":6501,"post":false}`, base),
		"incoming commission":          fmt.Sprintf(`{%s,"direction":"incoming","bank_account_id":1010,"net_amount_cents":250,"commission_cents":100,"commission_account_id":6503,"post":false}`, base),
		"outgoing penalty no account":  fmt.Sprintf(`{%s,"direction":"outgoing","bank_account_id":1010,"net_amount_cents":250,"penalty_cents":100}`, base),
		"outgoing interest no account": fmt.Sprintf(`{%s,"direction":"outgoing","bank_account_id":1010,"net_amount_cents":250,"interest_cents":100}`, base),
		"incoming interest no account": fmt.Sprintf(`{%s,"direction":"incoming","bank_account_id":1010,"net_amount_cents":250,"interest_cents":100}`, base),
		"non-bank bank account":        fmt.Sprintf(`{%s,"direction":"outgoing","bank_account_id":6501,"net_amount_cents":250,"post":false}`, base),
		"negative net":                 fmt.Sprintf(`{%s,"direction":"outgoing","bank_account_id":1010,"net_amount_cents":-1}`, base),
		"net over the bound":           fmt.Sprintf(`{%s,"direction":"outgoing","bank_account_id":1010,"net_amount_cents":1000000000000}`, base),
		"unknown direction":            fmt.Sprintf(`{%s,"direction":"sideways","bank_account_id":1010,"net_amount_cents":250}`, base),
	}
	for name, body := range refused {
		t.Run(name, func(t *testing.T) {
			a.request(http.MethodPost, path, payments.Plaintext, "", body, http.StatusUnprocessableEntity)
		})
	}

	paid := readData[ledger.TaxPayment](t, a.request(http.MethodPost, path, payments.Plaintext, "",
		fmt.Sprintf(`{%s,"direction":"outgoing","bank_account_id":1010,"net_amount_cents":500,
			"penalty_cents":100,"penalty_account_id":6501,"interest_cents":50,"interest_account_id":6502,
			"commission_cents":25,"commission_account_id":6503}`, base), http.StatusCreated))
	if paid.Direction != "outgoing" || paid.Total != 675 {
		t.Fatalf("outgoing payment = %+v", paid)
	}
	if paid.JournalEntryID == nil {
		t.Fatal("outgoing payment did not post")
	}
	entry := bankingRecord(t, a, ledger.CollectionJournalEntries, *paid.JournalEntryID)
	lines, err := a.app.FindRecordsByFilter(ledger.CollectionJournalLines, "journal_entry = {:id}", "line_order", 0, 0,
		dbx.Params{"id": entry.Id})
	if err != nil {
		t.Fatal(err)
	}
	assertAPIJournalLeg(t, lines, bank.Id, 0, 675)
	assertAPIJournalLeg(t, lines, liability.Id, 500, 0)
	assertAPIJournalLeg(t, lines, penalty.Id, 100, 0)
	assertAPIJournalLeg(t, lines, interest.Id, 50, 0)
	assertAPIJournalLeg(t, lines, commission.Id, 25, 0)

	refund := readData[ledger.TaxPayment](t, a.request(http.MethodPost, path, payments.Plaintext, "",
		fmt.Sprintf(`{%s,"direction":"incoming","bank_account_id":1010,"net_amount_cents":250,"interest_cents":50,"interest_account_id":4500}`, base),
		http.StatusCreated))
	if refund.Direction != "incoming" || refund.Total != 300 || refund.JournalEntryID == nil {
		t.Fatalf("refund = %+v", refund)
	}
	refundEntry := bankingRecord(t, a, ledger.CollectionJournalEntries, *refund.JournalEntryID)
	refundLines, err := a.app.FindRecordsByFilter(ledger.CollectionJournalLines, "journal_entry = {:id}", "line_order", 0, 0,
		dbx.Params{"id": refundEntry.Id})
	if err != nil {
		t.Fatal(err)
	}
	assertAPIJournalLeg(t, refundLines, bank.Id, 300, 0)
	assertAPIJournalLeg(t, refundLines, liability.Id, 0, 250)
	assertAPIJournalLeg(t, refundLines, interestIncome.Id, 0, 50)
}
