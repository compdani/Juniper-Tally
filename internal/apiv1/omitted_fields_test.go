package apiv1

import (
	"net/http"
	"strings"
	"testing"

	"github.com/compdani/lineledger/internal/ledger"
)

// An update that leaves out an optional header field keeps it. Null or an
// empty value clears it.
func TestDocumentUpdateKeepsOmittedFields(t *testing.T) {
	a := newAPITest(t)
	key := a.issue(a.path, a.token, `["*"]`).Plaintext
	customer := setupInvoiceBooks(t, a)
	a.bankRecAccount(a.company.Id, 1000, "1000", "Checking", "asset", "bank", "debit", "")
	a.save(ledger.CollectionContacts, map[string]any{
		"public_id": 702, "company": a.company.Id, "display_name": "Rep", "is_employee": true, "is_active": true,
	})
	style := a.save(ledger.CollectionFormStyles, map[string]any{
		"public_id": 31, "company": a.company.Id, "name": "Letterhead",
	})
	contact := itoa(int64(customer.GetInt("public_id")))
	lines := `"lines":[{"account_id":4000,"quantity":"1","unit_price_cents":25000}]`
	for _, tc := range []struct {
		resource, collection, required, optional, cleared string
		want                                              map[string]string
	}{
		{
			"invoices", ledger.CollectionInvoices, `"post":false,"contact_id":` + contact + `,"invoice_date":"2026-05-01",` + lines,
			`,"sales_rep_id":702,"form_style_id":31,"memo":"May","customer_po":"PO-1"`,
			`,"sales_rep_id":null,"form_style_id":null,"memo":"","customer_po":null`,
			map[string]string{"memo": "May", "customer_po": "PO-1", "form_style": style.Id, "sales_rep": "*"},
		},
		{
			"credit-memos", ledger.CollectionCreditMemos, `"post":false,"contact_id":` + contact + `,"credit_memo_date":"2026-05-01",` + lines,
			`,"sales_rep_id":702,"memo":"May"`, `,"sales_rep_id":null,"memo":null`,
			map[string]string{"memo": "May", "sales_rep": "*"},
		},
		{
			"receipts", ledger.CollectionCustomerReceipts, `"post":false,"contact_id":` + contact + `,"receipt_date":"2026-05-03","deposit_to_account_id":1000,"amount_cents":4000`,
			`,"memo":"May","reference":"1042"`, `,"memo":"","reference":""`,
			map[string]string{"memo": "May", "reference": "1042"},
		},
	} {
		t.Run(tc.resource, func(t *testing.T) {
			path := "/api/v1/" + tc.resource
			created := readData[map[string]any](t, a.request(http.MethodPost, path, key, "", "{"+tc.required+tc.optional+"}", http.StatusCreated))
			id := int64(created["id"].(float64))
			path += "/" + itoa(id)
			check := func(step string, cleared bool) {
				t.Helper()
				rec, err := a.app.FindFirstRecordByData(tc.collection, "public_id", id)
				if err != nil {
					t.Fatal(err)
				}
				for field, want := range tc.want {
					got := rec.GetString(field)
					if cleared && got != "" || !cleared && (got == "" || want != "*" && got != want) {
						t.Errorf("%s: %s = %q", step, field, got)
					}
				}
			}
			a.request(http.MethodPatch, path, key, "", "{"+tc.required+"}", http.StatusOK)
			check("omitted", false)
			a.request(http.MethodPut, path, key, "", "{"+strings.TrimSpace(tc.required+tc.cleared)+"}", http.StatusOK)
			check("cleared", true)
		})
	}
}
