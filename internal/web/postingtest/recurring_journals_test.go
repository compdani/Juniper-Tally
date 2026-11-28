package postingtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/compdani/lineledger/internal/web"
)

func TestRecurringJournalCRUDClonesTenantTemplate(t *testing.T) {
	f := newTemplateRouteFixture(t)
	base := web.APIPrefix + "/companies/template-fixture"
	path := base + "/recurring-journal-entries"
	f.do(t, http.MethodPost, base+"/accounts", `{"code":"1000","name":"Cash","subtype":"bank","active":true}`, nil, http.StatusCreated)
	f.do(t, http.MethodPost, base+"/accounts", `{"code":"4000","name":"Sales","subtype":"income","active":true}`, nil, http.StatusCreated)
	response := f.do(t, http.MethodPost, base+"/journal-entry-templates",
		`{"name":"Reusable","lines":[{"account_id":1,"debit":"12.30"},{"account_id":2,"credit":"12.30"}]}`, nil, http.StatusCreated)
	var template struct {
		ID int64
	}
	if err := json.Unmarshal(response.Body.Bytes(), &template); err != nil {
		t.Fatal(err)
	}
	input := fmt.Sprintf(`{"name":"Monthly","frequency":"monthly","day_anchor":"last_business_day","start_date":"2026-10-01","end_type":"never","journal_entry_template_id":%d}`, template.ID)
	response = f.do(t, http.MethodPost, path, input, nil, http.StatusCreated)
	var recurring struct {
		ID      string
		NextRun string `json:"next_run_date"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &recurring); err != nil || recurring.ID == "" || recurring.NextRun != "2026-10-30" {
		t.Fatalf("invalid schedule response %s (%v)", response.Body, err)
	}
	idPath := path + "/" + recurring.ID
	f.doAs(t, f.customToken, http.MethodGet, idPath, "", nil, http.StatusForbidden)
	f.do(t, http.MethodGet, strings.Replace(idPath, "/template-fixture/", "/other-fixture/", 1), "", nil, http.StatusNotFound)
	f.do(t, http.MethodDelete, fmt.Sprintf("%s/journal-entry-templates/%d", base, template.ID), "", nil, http.StatusNoContent)
	response = f.do(t, http.MethodGet, idPath, "", nil, http.StatusOK)
	if !strings.Contains(response.Body.String(), `"debit_cents":1230`) || !strings.Contains(response.Body.String(), `"memo":"Reusable"`) {
		t.Fatalf("snapshot missing from schedule %s", response.Body)
	}
	input = `{"name":"Edited","frequency":"weekly","start_date":"2027-01-01","end_type":"after_occurrences","max_occurrences":2,"lines":[{"account_id":1,"debit_cents":500},{"account_id":2,"credit_cents":500}]}`
	f.do(t, http.MethodPut, idPath, strings.TrimSuffix(input, "}")+`,"expected_updated":"stale"}`, nil, http.StatusConflict)
	response = f.do(t, http.MethodPut, idPath, input, nil, http.StatusOK)
	if !strings.Contains(response.Body.String(), `"next_run_date":"2027-01-01"`) {
		t.Fatalf("unedited next date %s", response.Body)
	}
	f.do(t, http.MethodGet, path, "", nil, http.StatusOK)
	f.do(t, http.MethodDelete, idPath, "", nil, http.StatusNoContent)
	f.do(t, http.MethodGet, idPath, "", nil, http.StatusNotFound)
}
