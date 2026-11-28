package apiv1

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"github.com/compdani/lineledger/internal/ledger"
)

func TestTaxReturnAndPaymentV1Lifecycle(t *testing.T) {
	a := newAPITest(t)
	returns := a.issue(a.path, a.token, `["tax-returns:write","tax-returns:read"]`)
	payments := a.issue(a.path, a.token, `["tax-return-payments:write","tax-return-payments:read"]`)
	journals := a.issue(a.path, a.token, `["journal-entries:write"]`)
	bank := a.bankRecAccount(a.company.Id, 1010, "1010", "Bank", "asset", "bank", "debit", "")
	liability := a.bankRecAccount(a.company.Id, 2200, "2200", "Tax payable", "liability", "tax_payable", "credit", "")
	expense := a.bankRecAccount(a.company.Id, 6500, "6500", "Adjustments", "expense", "expense", "debit", "")
	agency := a.save("tax_agencies", map[string]any{"public_id": 1, "company": a.company.Id, "name": "Agency", "liability_account": liability.Id, "is_active": true})
	manual := func(date string, amount int) int64 {
		t.Helper()
		resp := a.request(http.MethodPost, "/api/v1/journal-entries", journals.Plaintext, "",
			journalBody(date, "Tax fixture", 6500, 2200, int64(amount), ""), http.StatusCreated)
		var posted struct{ ID int64 }
		posted = readData[struct{ ID int64 }](t, resp)
		var lineID int64
		err := a.app.DB().NewQuery(`SELECT l.public_id FROM journal_lines l JOIN journal_entries j ON l.journal_entry = j.id
			WHERE l.company = {:company} AND j.public_id = {:entry} AND l.account = {:account}`).
			Bind(dbx.Params{"company": a.company.Id, "entry": posted.ID, "account": liability.Id}).Row(&lineID)
		if err != nil {
			t.Fatal(err)
		}
		return lineID
	}
	manual("2026-04-01", 1000)
	excluded := manual("2026-05-01", 500)
	included := manual("2026-05-02", 750)
	path := "/api/v1/tax-returns"
	base := fmt.Sprintf(`"tax_agency_id":%d,"period_start":"2026-05-01","period_end":"2026-05-31"`, agency.GetInt("public_id"))
	createdResponse := a.request(http.MethodPost, path, returns.Plaintext, "",
		fmt.Sprintf(`{%s,"tax_return_no":"TR-fixture","excluded_journal_line_ids":[%d]}`, base, excluded), http.StatusCreated)
	created := readData[ledger.TaxFiling](t, createdResponse)
	if created.Net != 750 || created.Status != "draft" || created.Lines == nil || len(*created.Lines) != 0 {
		t.Fatalf("draft return = %+v, response=%s", created, createdResponse.Body)
	}
	idPath := path + "/" + itoa(created.ID)
	a.request(http.MethodGet, idPath, payments.Plaintext, "", "", http.StatusForbidden)
	updated := readData[ledger.TaxFiling](t, a.request(http.MethodPatch, idPath, returns.Plaintext, "",
		fmt.Sprintf(`{%s,"filing_reference":"May ref","adjustments":[{"kind":"other","account_id":6500,"amount_cents":25}]}`, base), http.StatusOK))
	if updated.Net != 775 || updated.FilingReference == nil || *updated.FilingReference != "May ref" {
		t.Fatalf("updated return = %+v", updated)
	}
	a.request(http.MethodGet, idPath, returns.Plaintext, "", "", http.StatusOK)
	filtered := a.request(http.MethodGet, path+"?search=May&status=draft", returns.Plaintext, "", "", http.StatusOK)
	if !strings.Contains(filtered.Body.String(), "TR-fixture") {
		t.Fatalf("filtered return response = %s", filtered.Body)
	}
	a.request(http.MethodPost, idPath+"/file", returns.Plaintext, "", "", http.StatusUnprocessableEntity)
	filed := readData[ledger.TaxFiling](t, a.request(http.MethodPost, idPath+"/file", returns.Plaintext, "",
		`{"accepted_difference_cents":1500}`, http.StatusOK))
	if filed.Status != "filed" || filed.JournalEntryID == nil || filed.Reconciliation["projected_cents"] != 2275 ||
		filed.Lines == nil || len(*filed.Lines) != 1 || (*filed.Lines)[0].LineID != included {
		t.Fatalf("filed return = %+v", filed)
	}
	a.request(http.MethodDelete, idPath, returns.Plaintext, "", "", http.StatusConflict)
	overlap := readData[ledger.TaxFiling](t, a.request(http.MethodPost, path, returns.Plaintext, "", "{"+base+"}", http.StatusCreated))
	a.request(http.MethodPost, path+"/"+itoa(overlap.ID)+"/file", returns.Plaintext, "", "", http.StatusUnprocessableEntity)
	a.request(http.MethodDelete, path+"/"+itoa(overlap.ID), returns.Plaintext, "", "", http.StatusNoContent)

	payPath := "/api/v1/tax-return-payments"
	body := fmt.Sprintf(`"payment_date":"2026-06-03","direction":"outgoing","bank_account_id":%d,"net_amount_cents":775,"interest_cents":20,"interest_account_id":%d`,
		bank.GetInt("public_id"), expense.GetInt("public_id"))
	payment := readData[ledger.TaxPayment](t, a.request(http.MethodPost, payPath, payments.Plaintext, "",
		fmt.Sprintf(`{%s,"tax_return_id":%d,"post":false}`, body, filed.ID), http.StatusCreated))
	if payment.Status != "draft" || payment.Total != 795 {
		t.Fatalf("draft payment = %+v", payment)
	}
	payID := payPath + "/" + itoa(payment.ID)
	a.request(http.MethodPatch, payID, payments.Plaintext, "", "{"+body+"}", http.StatusOK)
	posted := readData[ledger.TaxPayment](t, a.request(http.MethodPost, payID+"/post", payments.Plaintext, "", "", http.StatusOK))
	if posted.Status != "posted" || posted.JournalEntryID == nil {
		t.Fatalf("posted payment = %+v", posted)
	}
	entry := bankingRecord(t, a, ledger.CollectionJournalEntries, *posted.JournalEntryID)
	lines, err := a.app.FindRecordsByFilter(ledger.CollectionJournalLines, "journal_entry = {:id}", "line_order", 0, 0, dbx.Params{"id": entry.Id})
	if err != nil {
		t.Fatal(err)
	}
	assertAPIJournalLeg(t, lines, bank.Id, 0, 795)
	assertAPIJournalLeg(t, lines, liability.Id, 775, 0)
	assertAPIJournalLeg(t, lines, expense.Id, 20, 0)
	a.request(http.MethodGet, payID, payments.Plaintext, "", "", http.StatusOK)
	a.request(http.MethodGet, payPath+"?status=posted", payments.Plaintext, "", "", http.StatusOK)
	a.request(http.MethodPatch, payID, payments.Plaintext, "", "{"+body+"}", http.StatusConflict)
	reversed := readData[ledger.TaxPayment](t, a.request(http.MethodDelete, payID, payments.Plaintext, "", "", http.StatusOK))
	if reversed.Status != "void" || reversed.VoidedAt == nil {
		t.Fatalf("voided payment = %+v", reversed)
	}
	credit := readData[ledger.TaxPayment](t, a.request(http.MethodPost, payPath, payments.Plaintext, "",
		fmt.Sprintf(`{"tax_return_id":%d,"payment_date":"2026-06-03","direction":"incoming","bank_account_id":1010,"net_amount_cents":500}`, filed.ID), http.StatusCreated))
	if credit.JournalEntryID == nil || credit.Status != "posted" {
		t.Fatalf("refund = %+v", credit)
	}
	a.request(http.MethodDelete, payPath+"/"+itoa(credit.ID), payments.Plaintext, "", "", http.StatusOK)
	voided := readData[ledger.TaxFiling](t, a.request(http.MethodPost, idPath+"/void", returns.Plaintext, "",
		`{"void_reason":"Correction"}`, http.StatusOK))
	if voided.Status != "void" || voided.VoidReason == nil || *voided.VoidReason != "Correction" {
		t.Fatalf("voided filing = %+v", voided)
	}
}
