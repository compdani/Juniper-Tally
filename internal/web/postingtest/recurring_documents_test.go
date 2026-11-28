package postingtest

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"github.com/compdani/lineledger/internal/web"
)

func TestRecurringDocumentStaffCRUD(t *testing.T) {
	f := newTemplateRouteFixture(t)
	base := web.APIPrefix + "/companies/template-fixture"
	invoices := base + "/recurring-documents/invoice"
	bills := base + "/recurring-documents/bill"
	company, err := f.app.FindFirstRecordByFilter("companies", "slug = {:slug}", dbx.Params{"slug": "template-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	saveJournalRouteRecord(t, f.app, "contacts", map[string]any{
		"company": company.Id, "public_id": 11, "display_name": "Customer",
		"is_active": true, "is_customer": true, "is_vendor": true,
	})
	f.do(t, http.MethodPost, base+"/accounts", `{"code":"4000","name":"Sales","subtype":"income","active":true}`, nil, http.StatusCreated)
	input := `{"frequency":"monthly","day_anchor":"last_day","start_date":"2026-09-02","end_type":"never","automation_mode":"post_and_email","contact_id":11,"lines":[{"account_id":1,"quantity":"1.2500","unit_price_cents":200}]}`
	read := func(res []byte) (view struct {
		ID      string
		Mode    string `json:"automation_mode"`
		NextRun string `json:"next_run_date"`
	}) {
		t.Helper()
		if err := json.Unmarshal(res, &view); err != nil {
			t.Fatal(err)
		}
		return view
	}
	invoice := read(f.do(t, http.MethodPost, invoices, input, nil, http.StatusCreated).Body.Bytes())
	if invoice.Mode != "post_and_email" || invoice.NextRun != "2026-09-30" || invoice.ID == "" {
		t.Fatalf("invoice schedule = %+v", invoice)
	}
	f.do(t, http.MethodGet, bills+"/"+invoice.ID, "", nil, http.StatusNotFound)
	f.do(t, http.MethodPut, invoices+"/"+invoice.ID, strings.TrimSuffix(input, "}")+`,"expected_updated":"stale"}`, nil, http.StatusConflict)
	f.do(t, http.MethodGet, invoices+"/"+invoice.ID, "", nil, http.StatusOK)
	f.do(t, http.MethodGet, invoices, "", nil, http.StatusOK)
	f.do(t, http.MethodDelete, invoices+"/"+invoice.ID, "", nil, http.StatusNoContent)
	f.do(t, http.MethodGet, invoices+"/"+invoice.ID, "", nil, http.StatusNotFound)

	bill := read(f.do(t, http.MethodPost, bills, input, nil, http.StatusCreated).Body.Bytes())
	if bill.Mode != "draft" || bill.NextRun != "2026-09-30" {
		t.Fatalf("bill schedule = %+v", bill)
	}
}
