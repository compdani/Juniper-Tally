package postingtest

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/compdani/lineledger/internal/ledger"
)

func (e *parityEnv) enrollEmployee(t *testing.T, contactID int64, rate int64) {
	t.Helper()
	e.json(http.MethodPost, e.base("parity-co")+"/payroll/profiles", fmt.Sprintf(`{
		"contact_id":%d,"pay_frequency":"biweekly","pay_type":"salary","rate_cents":%d,
		"vacation_rate_bps":400,"tax_id":"TEST-ID-042","active":true,"hire_date":"2026-01-01"
	}`, contactID, rate), e.payrollTok, http.StatusOK, nil)
}

func TestParityRowsPayroll(t *testing.T) {
	t.Setenv("LINELEDGER_PAYROLL_TAX_ID_KEY", "0123456789abcdef0123456789abcdef")
	e := newParityEnv(t)
	base := e.base("parity-co") + "/payroll"
	e.enrollEmployee(t, 6003, 7800000)

	t.Run("web.payroll.index", func(t *testing.T) {
		e.t = t
		var nav struct {
			Groups []struct {
				Items []struct {
					Key   string `json:"key"`
					Label string `json:"label"`
				} `json:"items"`
			} `json:"groups"`
		}
		e.json(http.MethodGet, e.base("parity-co")+"/navigation", "", e.payrollTok, http.StatusOK, &nav)
		found := false
		for _, group := range nav.Groups {
			for _, item := range group.Items {
				if item.Key == "payroll.overview" || item.Key == "payroll.employees" {
					found = true
				}
			}
		}
		if !found {
			t.Fatalf("payroll navigation missing: %+v", nav.Groups)
		}
		// The hub's server-side feature gate: payroll switched off is a 404.
		e.company.Set("features_payroll", false)
		if err := e.app.Save(e.company); err != nil {
			t.Fatal(err)
		}
		e.do(http.MethodGet, e.base("parity-co")+"/payroll/pay-runs", "", e.payrollTok, http.StatusNotFound)
		e.company.Set("features_payroll", true)
		if err := e.app.Save(e.company); err != nil {
			t.Fatal(err)
		}
		e.do(http.MethodGet, base+"/pay-runs", "", e.customersTok, http.StatusForbidden)
	})

	t.Run("web.payroll.employees.index", func(t *testing.T) {
		e.t = t
		var list struct {
			Items []map[string]any `json:"items"`
		}
		e.json(http.MethodGet, base+"/profiles", "", e.payrollTok, http.StatusOK, &list)
		if len(list.Items) != 1 {
			t.Fatalf("profiles = %+v", list.Items)
		}
		item := list.Items[0]
		if item["contact_id"].(float64) != 6003 || item["has_tax_id"] != true {
			t.Fatalf("profile row = %+v", item)
		}
		if _, leaked := item["tax_id_encrypted"]; leaked {
			t.Fatalf("profile leaked encrypted tax id: %+v", item)
		}
		e.do(http.MethodGet, base+"/profiles", "", e.customersTok, http.StatusForbidden)
		e.do(http.MethodGet, e.base("other-parity")+"/payroll/profiles", "", e.payrollTok, http.StatusNotFound)
	})

	t.Run("web.payroll.employees.setup", func(t *testing.T) {
		e.t = t
		var detail map[string]any
		e.json(http.MethodGet, base+"/profiles/6003", "", e.payrollTok, http.StatusOK, &detail)
		if detail["hire_date"] != "2026-01-01" || detail["pay_frequency"] != "biweekly" {
			t.Fatalf("profile detail = %+v", detail)
		}
		// A non-employee cannot be enrolled; a foreign contact id is not found.
		e.do(http.MethodPost, base+"/profiles", `{"contact_id":6001,"pay_frequency":"biweekly","pay_type":"salary",
			"rate_cents":100,"active":true,"hire_date":"2026-01-01"}`, e.payrollTok, http.StatusBadRequest)
		e.do(http.MethodPost, base+"/profiles", `{"contact_id":6101,"pay_frequency":"biweekly","pay_type":"salary",
			"rate_cents":100,"active":true,"hire_date":"2026-01-01"}`, e.payrollTok, http.StatusBadRequest)
		e.do(http.MethodPost, base+"/profiles", `{"contact_id":6003,"pay_frequency":"biweekly","pay_type":"salary",
			"rate_cents":100,"active":true,"hire_date":"2026-01-01"}`, e.customersTok, http.StatusForbidden)
	})

	runInput := func(employee int64) string {
		return fmt.Sprintf(`{"pay_frequency":"biweekly","period_start":"2026-03-01","period_end":"2026-03-14",
			"pay_date":"2026-03-15","items":[{"contact_id":%d}]}`, employee)
	}
	var run ledger.PayRunResult
	t.Run("web.pay-runs.create", func(t *testing.T) {
		e.t = t
		var created ledger.PayRunResult
		e.json(http.MethodPost, base+"/pay-runs", runInput(6003), e.payrollTok, http.StatusCreated, &created)
		run = created
		if created.ID == 0 || created.Status != "calculated" || created.GrossCents != 312000 ||
			created.NetCents != 312000 || created.EmployeeDeductionsCents != 0 {
			t.Fatalf("pay run = %+v", created)
		}
		e.do(http.MethodPost, base+"/pay-runs", `{"pay_frequency":"biweekly","period_start":"2026-03-14",
			"period_end":"2026-03-01","pay_date":"2026-03-15","items":[{"contact_id":6003}]}`,
			e.payrollTok, http.StatusBadRequest)
		e.do(http.MethodPost, base+"/pay-runs", runInput(6001), e.payrollTok, http.StatusBadRequest)
		e.do(http.MethodPost, base+"/pay-runs", runInput(6003), e.customersTok, http.StatusForbidden)
	})

	t.Run("web.pay-runs.index", func(t *testing.T) {
		e.t = t
		var list struct {
			Items []map[string]any `json:"items"`
		}
		e.json(http.MethodGet, base+"/pay-runs", "", e.payrollTok, http.StatusOK, &list)
		if len(list.Items) != 1 || list.Items[0]["status"] != "calculated" ||
			list.Items[0]["gross_cents"].(float64) != 312000 {
			t.Fatalf("pay run list = %+v", list.Items)
		}
		e.do(http.MethodGet, base+"/pay-runs", "", e.customersTok, http.StatusForbidden)
		e.do(http.MethodGet, e.base("other-parity")+"/payroll/pay-runs", "", e.payrollTok, http.StatusNotFound)
	})

	t.Run("web.pay-runs.edit", func(t *testing.T) {
		e.t = t
		var recalculated ledger.PayRunResult
		e.json(http.MethodPost, fmt.Sprintf("%s/pay-runs/%d/actions/recalculate", base, run.ID),
			`{"pay_frequency":"biweekly","period_start":"2026-03-01","period_end":"2026-03-14",
			"pay_date":"2026-03-16","items":[{"contact_id":6003}]}`, e.payrollTok, http.StatusOK, &recalculated)
		if recalculated.ID != run.ID || recalculated.PayDate != "2026-03-16" {
			t.Fatalf("recalculated = %+v", recalculated)
		}
		e.do(http.MethodPost, e.base("other-parity")+fmt.Sprintf("/payroll/pay-runs/%d/actions/recalculate", run.ID),
			runInput(6003), e.payrollTok, http.StatusNotFound)
	})

	t.Run("web.pay-runs.show", func(t *testing.T) {
		e.t = t
		var detail ledger.PayRunResult
		e.json(http.MethodGet, fmt.Sprintf("%s/pay-runs/%d", base, run.ID), "", e.payrollTok, http.StatusOK, &detail)
		if detail.ID != run.ID || len(detail.Items) != 1 || detail.Items[0].ContactID != 6003 ||
			detail.Items[0].GrossCents != 312000 {
			t.Fatalf("pay run detail = %+v", detail)
		}
		// Posting builds the exact payroll journal; a second post conflicts.
		var posted ledger.PayRunResult
		e.json(http.MethodPost, fmt.Sprintf("%s/pay-runs/%d/actions/post", base, run.ID), `{
			"wages_expense_account_id":5000,"employer_tax_expense_account_id":5000,
			"income_tax_payable_account_id":2100,"net_pay_clearing_account_id":2000
		}`, e.payrollTok, http.StatusOK, &posted)
		if posted.Status != "posted" || posted.JournalEntryID == 0 {
			t.Fatalf("posted run = %+v", posted)
		}
		e.do(http.MethodPost, fmt.Sprintf("%s/pay-runs/%d/actions/post", base, run.ID), `{
			"wages_expense_account_id":5000,"employer_tax_expense_account_id":5000,
			"income_tax_payable_account_id":2100,"net_pay_clearing_account_id":2000
		}`, e.payrollTok, http.StatusConflict)
		e.do(http.MethodGet, e.base("other-parity")+fmt.Sprintf("/payroll/pay-runs/%d", run.ID), "", e.payrollTok, http.StatusNotFound)
		e.do(http.MethodGet, fmt.Sprintf("%s/pay-runs/%d", base, run.ID), "", e.customersTok, http.StatusForbidden)
	})
}
