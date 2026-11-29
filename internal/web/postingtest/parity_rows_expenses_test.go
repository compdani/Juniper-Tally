package postingtest

import (
	"fmt"
	"net/http"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"github.com/compdani/lineledger/internal/editlock"
	"github.com/compdani/lineledger/internal/ledger"
)

func (e *parityEnv) createExpense(t *testing.T, reference, date string, cents ledger.Cents, taxCodeID int64) ledger.ExpenseResult {
	t.Helper()
	tax := ""
	if taxCodeID != 0 {
		tax = fmt.Sprintf(`,"tax_code_id":%d`, taxCodeID)
	}
	var out ledger.ExpenseResult
	e.json(http.MethodPost, e.base("parity-co")+"/expenses", fmt.Sprintf(`{
		"payment_account_id":1000,"expense_date":%q,"reference":%q,"payee_name":"Office Store","memo":"Expense",
		"lines":[{"account_id":5000,"description":"Supplies","amount_cents":%d%s}]
	}`, date, reference, cents, tax), e.vendorsTok, http.StatusCreated, &out)
	return out
}

func TestParityRowsExpenses(t *testing.T) {
	e := newParityEnv(t)
	base := e.base("parity-co") + "/expenses"

	t.Run("web.expenses.create", func(t *testing.T) {
		e.t = t
		created := e.createExpense(t, "EXP-1", "2026-10-01", 4000, 301)
		if created.Status != "draft" || created.AmountCents != 4200 || created.Reference != "EXP-1" || len(created.Lines) != 1 {
			t.Fatalf("expense = %+v", created)
		}
		if created.Lines[0].TaxCents != 200 {
			t.Fatalf("expense tax = %+v", created.Lines[0])
		}
		e.do(http.MethodPost, base, `{"payment_account_id":4000,"expense_date":"2026-10-01","payee_name":"X",
			"lines":[{"account_id":5000,"amount_cents":100}]}`, e.vendorsTok, http.StatusUnprocessableEntity)
		e.do(http.MethodPost, base, `{"payment_account_id":1000,"expense_date":"2026-10-01","payee_name":"X",
			"lines":[{"account_id":6001,"amount_cents":100}]}`, e.vendorsTok, http.StatusUnprocessableEntity)
		e.do(http.MethodPost, base, `{"payment_account_id":1000,"expense_date":"2026-10-01","payee_name":"X","lines":[]}`,
			e.vendorsTok, http.StatusUnprocessableEntity)
		e.do(http.MethodPost, base, `{"payment_account_id":1000,"expense_date":"2026-10-01","payee_name":"X",
			"lines":[{"account_id":5000,"amount_cents":100}]}`, e.bankingTok, http.StatusForbidden)
		e.do(http.MethodGet, base, "", e.bankingTok, http.StatusForbidden)
		e.do(http.MethodGet, e.base("other-parity")+"/expenses", "", e.ownerTok, http.StatusNotFound)
	})

	t.Run("web.expenses.index", func(t *testing.T) {
		e.t = t
		for i := 0; i < 3; i++ {
			e.createExpense(t, fmt.Sprintf("EXP-IDX-%d", i), fmt.Sprintf("2026-10-%02d", i+1), ledger.Cents(1000+i), 0)
		}
		var list struct {
			Items []ledger.ExpenseResult `json:"items"`
		}
		e.json(http.MethodGet, base+"?search=EXP-IDX-", "", e.vendorsTok, http.StatusOK, &list)
		if len(list.Items) != 3 {
			t.Fatalf("expense search = %+v", list.Items)
		}
		if list.Items[0].Reference != "EXP-IDX-2" {
			t.Fatalf("expense order = %+v", list.Items)
		}
		e.json(http.MethodGet, base+"?search=EXP-IDX-1", "", e.vendorsTok, http.StatusOK, &list)
		if len(list.Items) != 1 || list.Items[0].AmountCents != 1001 {
			t.Fatalf("expense number search = %+v", list.Items)
		}
		e.json(http.MethodGet, base+"?search=office", "", e.vendorsTok, http.StatusOK, &list)
		if len(list.Items) < 4 {
			t.Fatalf("payee search = %d", len(list.Items))
		}
		e.json(http.MethodGet, base+"?status=draft", "", e.vendorsTok, http.StatusOK, &list)
		if len(list.Items) < 4 {
			t.Fatalf("status filter = %d", len(list.Items))
		}
		e.do(http.MethodGet, base, "", e.bankingTok, http.StatusForbidden)
		e.do(http.MethodGet, e.base("other-parity")+"/expenses", "", e.ownerTok, http.StatusNotFound)
	})

	t.Run("web.expenses.edit", func(t *testing.T) {
		e.t = t
		created := e.createExpense(t, "EXP-EDIT", "2026-10-02", 2000, 0)
		var updated ledger.ExpenseResult
		e.json(http.MethodPut, fmt.Sprintf("%s/%d", base, created.ID), `{"payment_account_id":1000,
			"expense_date":"2026-10-02","reference":"EXP-EDIT","payee_name":"Office Store","memo":"Changed",
			"lines":[{"account_id":5000,"description":"Changed","amount_cents":2500}]}`, e.vendorsTok, http.StatusOK, &updated)
		if updated.Memo != "Changed" || updated.AmountCents != 2500 {
			t.Fatalf("updated expense = %+v", updated)
		}
		e.do(http.MethodPut, e.base("other-parity")+fmt.Sprintf("/expenses/%d", created.ID), `{"payment_account_id":6001,
			"expense_date":"2026-10-02","lines":[{"account_id":6001,"amount_cents":1}]}`, e.otherTok, http.StatusNotFound)
		e.do(http.MethodPut, fmt.Sprintf("%s/%d", base, created.ID), `{"payment_account_id":1000,
			"expense_date":"2026-10-02","lines":[{"account_id":5000,"amount_cents":1}]}`, e.bankingTok, http.StatusForbidden)
	})

	t.Run("web.expenses.show", func(t *testing.T) {
		e.t = t
		created := e.createExpense(t, "EXP-SHOW", "2026-10-03", 8000, 301)
		var detail ledger.ExpenseResult
		e.json(http.MethodGet, fmt.Sprintf("%s/%d", base, created.ID), "", e.vendorsTok, http.StatusOK, &detail)
		if detail.AmountCents != 8400 || detail.Status != "draft" || len(detail.Lines) != 1 || detail.Lines[0].TaxCents != 400 {
			t.Fatalf("expense detail = %+v", detail)
		}
		e.do(http.MethodPost, fmt.Sprintf("%s/%d/actions/post", base, created.ID), "{}", e.vendorsTok, http.StatusOK)
		e.json(http.MethodGet, fmt.Sprintf("%s/%d", base, created.ID), "", e.vendorsTok, http.StatusOK, &detail)
		if detail.Status != "posted" || detail.JournalEntryID == nil {
			t.Fatalf("posted expense = %+v", detail)
		}
		e.do(http.MethodGet, e.base("other-parity")+fmt.Sprintf("/expenses/%d", created.ID), "", e.ownerTok, http.StatusNotFound)
		e.do(http.MethodGet, fmt.Sprintf("%s/%d", base, created.ID), "", e.bankingTok, http.StatusForbidden)
	})
}

func (e *parityEnv) lease(collection, recordID, userID string) (string, string) {
	e.t.Helper()
	lock, err := editlock.New(nil, nil).Acquire(e.app, userID, e.company.Id, collection, recordID, false)
	if err != nil || !lock.Acquired {
		e.t.Fatalf("acquire lease: %+v %v", lock, err)
	}
	return lock.Token, lock.Version
}

func TestParityRowsReimbursements(t *testing.T) {
	e := newParityEnv(t)
	base := e.base("parity-co") + "/reimbursements"
	create := func(number, date string, cents ledger.Cents) ledger.BillResult {
		t.Helper()
		var out ledger.BillResult
		e.json(http.MethodPost, base, fmt.Sprintf(`{"contact_id":6003,"bill_type":"employee_reimbursement","bill_no":%q,
			"bill_date":%q,"due_date":%q,"memo":"Travel",
			"lines":[{"account_id":5000,"description":"Mileage","quantity":"1","unit_price_cents":%d}]}`,
			number, date, date, cents), e.employeesTok, http.StatusCreated, &out)
		return out
	}

	t.Run("web.reimbursements.create", func(t *testing.T) {
		e.t = t
		created := create("REIM-1", "2026-10-01", 10000)
		if created.BillType != "employee_reimbursement" || created.TotalCents != 10000 || created.Status != "draft" {
			t.Fatalf("reimbursement = %+v", created)
		}
		e.do(http.MethodPost, base, `{"contact_id":6001,"bill_type":"employee_reimbursement","bill_no":"REIM-2",
			"bill_date":"2026-10-01","lines":[{"account_id":5000,"quantity":"1","unit_price_cents":100}]}`,
			e.employeesTok, http.StatusBadRequest)
		e.do(http.MethodPost, base, `{"contact_id":6101,"bill_type":"employee_reimbursement","bill_no":"REIM-3",
			"bill_date":"2026-10-01","lines":[{"account_id":5000,"quantity":"1","unit_price_cents":100}]}`,
			e.employeesTok, http.StatusBadRequest)
		e.do(http.MethodPost, base, `{"contact_id":6003,"bill_type":"employee_reimbursement","bill_no":"REIM-4",
			"bill_date":"2026-10-01","lines":[{"account_id":6001,"quantity":"1","unit_price_cents":100}]}`,
			e.employeesTok, http.StatusBadRequest)
		e.do(http.MethodGet, base, "", e.vendorsTok, http.StatusForbidden)
		e.do(http.MethodGet, e.base("other-parity")+"/reimbursements", "", e.ownerTok, http.StatusNotFound)
	})

	t.Run("web.reimbursements.index", func(t *testing.T) {
		e.t = t
		for i := 0; i < 3; i++ {
			create(fmt.Sprintf("REIM-IDX-%d", i), fmt.Sprintf("2026-10-%02d", i+1), ledger.Cents(1000+i))
		}
		var page struct {
			Items []ledger.BillResult `json:"items"`
			Meta  struct {
				Total   int `json:"total"`
				PerPage int `json:"per_page"`
			} `json:"meta"`
		}
		e.json(http.MethodGet, base+"?q=REIM-IDX-&status=draft", "", e.employeesTok, http.StatusOK, &page)
		if len(page.Items) != 3 {
			t.Fatalf("reimbursement list = %+v", page)
		}
		e.json(http.MethodGet, base+"?q=REIM-IDX-1", "", e.employeesTok, http.StatusOK, &page)
		if len(page.Items) != 1 || page.Items[0].BillNo != "REIM-IDX-1" {
			t.Fatalf("reimbursement search = %+v", page.Items)
		}
		e.do(http.MethodGet, base, "", e.vendorsTok, http.StatusForbidden)
		e.do(http.MethodGet, e.base("other-parity")+"/reimbursements", "", e.ownerTok, http.StatusNotFound)
	})

	t.Run("web.reimbursements.edit", func(t *testing.T) {
		e.t = t
		created := create("REIM-EDIT", "2026-10-02", 2000)
		record, err := e.app.FindFirstRecordByFilter(ledger.CollectionBills,
			"company = {:company} && public_id = {:id}", dbx.Params{"company": e.company.Id, "id": created.ID})
		if err != nil {
			t.Fatal(err)
		}
		token, version := e.lease(editlock.ResourceBills, record.Id, e.owner.Id)
		req := newJSONRequest(http.MethodPut, fmt.Sprintf("%s/%d", base, created.ID), `{"contact_id":6003,
			"bill_type":"employee_reimbursement","bill_no":"REIM-EDIT","bill_date":"2026-10-02","memo":"Changed",
			"lines":[{"account_id":5000,"description":"Changed","quantity":"1","unit_price_cents":2500}]}`)
		req.Header.Set("Authorization", "Bearer "+e.employeesTok)
		req.Header.Set("X-Edit-Lock-Token", token)
		req.Header.Set("X-Edit-Lock-Version", version)
		rec := serveJSON(e, req, http.StatusOK)
		var updated ledger.BillResult
		decodeInto(t, rec.Body.Bytes(), &updated)
		if updated.Memo != "Changed" || updated.TotalCents != 2500 {
			t.Fatalf("updated reimbursement = %+v", updated)
		}
		e.do(http.MethodPut, e.base("other-parity")+fmt.Sprintf("/reimbursements/%d", created.ID), `{"contact_id":6101,
			"bill_type":"employee_reimbursement","bill_no":"REIM-EDIT","bill_date":"2026-10-02",
			"lines":[{"account_id":6001,"quantity":"1","unit_price_cents":1}]}`, e.ownerTok, http.StatusNotFound)
		e.do(http.MethodPut, fmt.Sprintf("%s/%d", base, created.ID), `{"contact_id":6003,
			"bill_type":"employee_reimbursement","bill_no":"REIM-EDIT","bill_date":"2026-10-02",
			"lines":[{"account_id":5000,"quantity":"1","unit_price_cents":1}]}`, e.vendorsTok, http.StatusForbidden)
	})

	t.Run("web.reimbursements.show", func(t *testing.T) {
		e.t = t
		created := create("REIM-SHOW", "2026-10-03", 5000)
		var detail ledger.BillResult
		e.json(http.MethodGet, fmt.Sprintf("%s/%d", base, created.ID), "", e.employeesTok, http.StatusOK, &detail)
		if detail.TotalCents != 5000 || detail.Status != "draft" || detail.BillType != "employee_reimbursement" {
			t.Fatalf("reimbursement detail = %+v", detail)
		}
		e.do(http.MethodGet, e.base("other-parity")+fmt.Sprintf("/reimbursements/%d", created.ID), "", e.ownerTok, http.StatusNotFound)
		e.do(http.MethodGet, fmt.Sprintf("%s/%d", base, created.ID), "", e.vendorsTok, http.StatusForbidden)
		e.do(http.MethodGet, fmt.Sprintf("%s/%d/print", base, created.ID), "", e.employeesTok, http.StatusOK)
	})
}
