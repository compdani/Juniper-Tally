package apiv1

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// API keys have no payroll permission, so payroll entries carry no names and
// one total per account.
func TestJournalAPIMasksPayroll(t *testing.T) {
	a := newAPITest(t)
	account := func(id int, code, kind, subtype, normal string) string {
		return a.save("accounts", map[string]any{"company": a.company.Id, "public_id": id, "code": code, "name": code,
			"type": kind, "subtype": subtype, "normal_balance": normal, "is_active": true}).Id
	}
	wages, clearing := account(1, "6200", "expense", "expense", "debit"), account(2, "2440", "liability", "current_liability", "credit")
	pat := a.save("contacts", map[string]any{"company": a.company.Id, "public_id": 77, "display_name": "Pat", "is_employee": true, "is_active": true}).Id
	entry := a.save("journal_entries", map[string]any{"company": a.company.Id, "public_id": 5, "entry_no": "JE-5", "entry_date": "2026-09-30",
		"memo": "Payroll check 7 — Pat", "source_kind": "payroll_cheque", "is_posted": true, "posted_at": time.Now().UTC(), "revision": 1}).Id
	for i, line := range []map[string]any{
		{"account": wages, "debit_cents": 1100}, {"account": wages, "debit_cents": 2200},
		{"account": clearing, "credit_cents": 1100}, {"account": clearing, "credit_cents": 2200},
	} {
		line["company"], line["journal_entry"], line["public_id"], line["contact"] = a.company.Id, entry, 50+i, pat
		line["memo"], line["entry_date"], line["is_posted"], line["line_order"] = "Pat", "2026-09-30", true, i
		a.save("journal_lines", line)
	}
	key := a.issue(a.path, a.token, `["journal-entries:read"]`)
	for _, path := range []string{journalEntriesURL, journalEntriesURL + "/5"} {
		body := a.request(http.MethodGet, path, key.Plaintext, "", "", http.StatusOK).Body.String()
		if strings.Contains(body, "Pat") || strings.Contains(body, "77") || strings.Contains(body, "2200") ||
			!strings.Contains(body, `"memo":"Payroll"`) || !strings.Contains(body, `"total_debits_cents":3300`) {
			t.Fatalf("%s = %s", path, body)
		}
	}
	if body := a.request(http.MethodGet, journalEntriesURL+"?search=Pat", key.Plaintext, "", "", http.StatusOK).Body.String(); strings.Contains(body, "JE-5") {
		t.Fatalf("search finds the hidden memo: %s", body)
	}
}
