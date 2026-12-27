package postingtest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Staff without payroll access see "Payroll" and account totals, never who was
// paid or what each person earned.
func TestPayrollEntriesHideEmployeesWithoutPayrollAccess(t *testing.T) {
	e := newParityEnv(t)
	wages := e.account(6200, "6200", "Wages", "expense", "expense", "debit")
	clearing := e.account(2440, "2440", "Net pay clearing", "liability", "current_liability", "credit")
	second := e.contact(6004, "Quinn Employee", map[string]any{"is_employee": true, "is_vendor": true})
	const day = "2026-09-30"
	entry := func(id int64, memo, source string, lines []map[string]any) {
		t.Helper()
		rec := e.record("journal_entries", map[string]any{
			"company": e.company.Id, "public_id": id, "entry_no": fmt.Sprintf("JE-%d", id), "entry_date": day,
			"memo": memo, "source_kind": source, "is_posted": true, "posted_at": time.Now().UTC(), "revision": 1,
		})
		for i, line := range lines {
			line["company"], line["journal_entry"], line["public_id"] = e.company.Id, rec.Id, id*100+int64(i)
			line["entry_date"], line["is_posted"], line["line_order"] = day, true, i
			e.record("journal_lines", line)
		}
	}
	entry(801, "Pay Run RUN-9", "pay_run", []map[string]any{
		{"account": wages.Id, "debit_cents": 111100, "contact": e.employee.Id, "memo": "Wages Pat"},
		{"account": wages.Id, "debit_cents": 222200, "contact": second.Id, "memo": "Wages Quinn"},
		{"account": clearing.Id, "credit_cents": 111100, "contact": e.employee.Id, "memo": "Net pay"},
		{"account": clearing.Id, "credit_cents": 222200, "contact": second.Id, "memo": "Net pay"},
	})
	entry(802, "Payroll check 7 — Quinn Employee", "payroll_cheque", []map[string]any{
		{"account": clearing.Id, "debit_cents": 222200, "contact": second.Id, "memo": "Payroll check 7 — Quinn Employee"},
		{"account": e.bank.Id, "credit_cents": 222200, "contact": second.Id, "memo": "Payroll check 7 — Quinn Employee"},
	})
	entry(803, "Quinn supplies", "", []map[string]any{
		{"account": e.expense.Id, "debit_cents": 500, "contact": second.Id},
		{"account": e.bank.Id, "credit_cents": 500, "contact": second.Id},
	})
	run := e.record("pay_runs", map[string]any{
		"public_id": 9200, "company": e.company.Id, "pay_run_no": "RUN-9", "pay_frequency": "monthly",
		"period_start": "2026-09-01", "period_end": day, "pay_date": day, "status": "posted",
	})
	item := e.record("pay_run_items", map[string]any{"public_id": 9201, "company": e.company.Id, "pay_run": run.Id, "contact": second.Id})
	e.record("payroll_cheques", map[string]any{
		"public_id": 9202, "company": e.company.Id, "pay_run": run.Id, "pay_run_item": item.Id, "payee_contact": second.Id,
		"bank_account": e.bank.Id, "cheque_no": "7", "cheque_date": day, "payee_name": "Quinn Employee", "status": "posted", "amount_cents": 222200,
	})

	base := e.base("parity-co")
	period := "start=2026-09-01&end=2026-09-30"
	for _, page := range []struct {
		name, path, token string
		each              string // one person's pay, which must be merged away
	}{
		{"journal", base + "/journal-entries/801", e.accountingTok, "111100"},
		{"check journal", base + "/journal-entries/802", e.accountingTok, ""},
		{"general ledger", base + "/reports/general-ledger?" + period, e.reportsTok, "111100"},
		{"paged ledger", base + "/reports/general-ledger?per=25&" + period, e.reportsTok, "111100"},
		{"account ledger", base + "/reports/general-ledger?account=2440&" + period, e.reportsTok, ""},
		{"transactions", base + "/reports/transactions?" + period, e.reportsTok, "111100"},
		{"grouped transactions", base + "/reports/transactions?group=contact&" + period, e.reportsTok, "111100"},
	} {
		body := e.do(http.MethodGet, page.path, "", page.token, http.StatusOK).Body.String()
		if strings.Contains(body, "Payroll check") || strings.Contains(body, "Pat") || strings.Contains(body, "Wages Quinn") ||
			strings.Contains(body, "Net pay\"") || !strings.Contains(body, `"Payroll"`) || (page.each != "" && strings.Contains(body, page.each)) {
			t.Errorf("%s leaks payroll details: %s", page.name, body)
		}
		if owner := e.do(http.MethodGet, page.path, "", e.ownerTok, http.StatusOK).Body.String(); strings.Contains(owner, `"memo":"Payroll"`) {
			t.Errorf("%s hides payroll from the owner: %s", page.name, owner)
		}
	}

	var journals struct {
		Items []struct {
			Memo string `json:"memo"`
		} `json:"items"`
	}
	e.json(http.MethodGet, base+"/journal-entries?q=Quinn", "", e.accountingTok, http.StatusOK, &journals)
	if len(journals.Items) != 1 || journals.Items[0].Memo != "Quinn supplies" {
		t.Errorf("journal search = %+v", journals)
	}
	e.json(http.MethodGet, base+"/journal-entries?q=Quinn", "", e.ownerTok, http.StatusOK, &journals)
	if len(journals.Items) != 2 {
		t.Errorf("owner journal search = %+v", journals)
	}
	if body := e.do(http.MethodGet, base+"/search?q=Quinn", "", e.accountingTok, http.StatusOK).Body.String(); strings.Contains(body, "Payroll check") || !strings.Contains(body, "Quinn supplies") {
		t.Errorf("global search: %s", body)
	}

	// Vendor activity keeps the vendor's own entry and drops the pay.
	vendor := e.do(http.MethodGet, base+"/reports/vendor-activity?"+period, "", e.reportsTok, http.StatusOK).Body.String()
	if !strings.Contains(vendor, "Quinn supplies") || strings.Contains(vendor, "222200") {
		t.Errorf("vendor activity: %s", vendor)
	}
	if owner := e.do(http.MethodGet, base+"/reports/vendor-activity?"+period, "", e.ownerTok, http.StatusOK).Body.String(); !strings.Contains(owner, "222200") {
		t.Errorf("owner vendor activity: %s", owner)
	}

	// Banking still sees the amount to reconcile, without the name.
	checks := e.do(http.MethodGet, base+"/cheques", "", e.bankingTok, http.StatusOK).Body.String()
	if strings.Contains(checks, "Quinn") || !strings.Contains(checks, `"payee_name":"Payroll"`) || !strings.Contains(checks, "222200") {
		t.Errorf("checks: %s", checks)
	}
	if body := e.do(http.MethodGet, base+"/cheques?search=Quinn", "", e.bankingTok, http.StatusOK).Body.String(); strings.Contains(body, "222200") {
		t.Errorf("check search finds the payee: %s", body)
	}
	e.do(http.MethodPost, base+"/bank-reconciliations", `{"account_id":1000,"statement_date":"2026-09-30","ending_balance_cents":0}`, e.bankingTok, http.StatusCreated)
	recon := e.do(http.MethodGet, base+"/bank-reconciliations?account_id=1000", "", e.bankingTok, http.StatusOK).Body.String()
	if strings.Contains(recon, "Payroll check") || !strings.Contains(recon, `"memo":"Payroll"`) || !strings.Contains(recon, "222200") {
		t.Errorf("reconciliation: %s", recon)
	}
}
