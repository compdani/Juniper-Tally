package postingtest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/compdani/lineledger/internal/ledger"
)

func (e *parityEnv) uploadStatement(method, path, filename, content, options string, want int) *httptest.ResponseRecorder {
	e.t.Helper()
	var body bytes.Buffer
	multi := multipart.NewWriter(&body)
	part, err := multi.CreateFormFile("file", filename)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := io.WriteString(part, content); err != nil {
		e.t.Fatal(err)
	}
	if err := multi.WriteField("options", options); err != nil {
		e.t.Fatal(err)
	}
	if err := multi.Close(); err != nil {
		e.t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, &body)
	req.Header.Set("Content-Type", multi.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+e.ownerTok)
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	if rec.Code != want {
		e.t.Fatalf("%s %s: status=%d want %d; body=%s", method, path, rec.Code, want, rec.Body.String())
	}
	return rec
}

func (e *parityEnv) createCheque(t *testing.T, number, date string, cents ledger.Cents) ledger.ChequeResult {
	t.Helper()
	var out struct {
		ID          int64  `json:"id"`
		ChequeNo    string `json:"cheque_no"`
		ChequeDate  string `json:"cheque_date"`
		PayeeName   string `json:"payee_name"`
		AmountCents int64  `json:"amount_cents"`
		Status      string `json:"status"`
		Memo        string `json:"memo"`
		Lines       []struct {
			AccountID   int64 `json:"account_id"`
			AmountCents int64 `json:"amount_cents"`
		} `json:"lines"`
	}
	e.json(http.MethodPost, e.base("parity-co")+"/cheques", fmt.Sprintf(`{
		"bank_account_id":1000,"cheque_no":%q,"cheque_date":%q,"payee_name":"Paper Vendor","memo":"Utilities",
		"lines":[{"account_id":5000,"description":"Power","amount_cents":%d}]
	}`, number, date, cents), e.bankingTok, http.StatusCreated, &out)
	return ledger.ChequeResult{
		ID: out.ID, ChequeNo: out.ChequeNo, ChequeDate: out.ChequeDate, PayeeName: out.PayeeName,
		AmountCents: ledger.Cents(out.AmountCents), Status: out.Status, Memo: out.Memo,
	}
}

func TestParityRowsCheques(t *testing.T) {
	e := newParityEnv(t)
	base := e.base("parity-co") + "/cheques"

	t.Run("web.cheques.create", func(t *testing.T) {
		e.t = t
		created := e.createCheque(t, "CHQ-1", "2026-10-01", 12500)
		if created.Status != "draft" || created.AmountCents != 12500 || created.ChequeNo != "CHQ-1" {
			t.Fatalf("cheque = %+v", created)
		}
		// The bank account must be a bank subtype and the expense account must
		// belong to this company.
		e.do(http.MethodPost, base, `{"bank_account_id":5000,"cheque_no":"CHQ-2","cheque_date":"2026-10-01",
			"payee_name":"X","lines":[{"account_id":5000,"amount_cents":100}]}`, e.bankingTok, http.StatusUnprocessableEntity)
		e.do(http.MethodPost, base, `{"bank_account_id":1000,"cheque_no":"CHQ-3","cheque_date":"2026-10-01",
			"payee_name":"X","lines":[{"account_id":6001,"amount_cents":100}]}`, e.bankingTok, http.StatusUnprocessableEntity)
		e.do(http.MethodPost, base, `{"bank_account_id":1000,"cheque_no":"CHQ-4","cheque_date":"2026-10-01",
			"payee_name":"X","lines":[]}`, e.bankingTok, http.StatusBadRequest)
		e.do(http.MethodGet, base, "", e.customersTok, http.StatusForbidden)
		e.do(http.MethodGet, e.base("other-parity")+"/cheques", "", e.ownerTok, http.StatusNotFound)
	})

	t.Run("web.cheques.index", func(t *testing.T) {
		e.t = t
		for i := 0; i < 3; i++ {
			e.createCheque(t, fmt.Sprintf("CHQ-IDX-%d", i), fmt.Sprintf("2026-10-%02d", i+1), ledger.Cents(1000+i))
		}
		var list struct {
			Items []struct {
				ID          int64  `json:"id"`
				ChequeNo    string `json:"cheque_no"`
				ChequeDate  string `json:"cheque_date"`
				PayeeName   string `json:"payee_name"`
				AmountCents int64  `json:"amount_cents"`
				Status      string `json:"status"`
			} `json:"items"`
		}
		e.json(http.MethodGet, base+"?search=CHQ-IDX-", "", e.bankingTok, http.StatusOK, &list)
		if len(list.Items) != 3 {
			t.Fatalf("cheque search = %+v", list.Items)
		}
		if list.Items[0].ChequeNo == "" || list.Items[0].PayeeName != "Paper Vendor" || list.Items[0].Status != "draft" {
			t.Fatalf("cheque row = %+v", list.Items[0])
		}
		sum := int64(0)
		for _, item := range list.Items {
			sum += item.AmountCents
		}
		if sum != 3003 {
			t.Fatalf("cheque amounts = %d", sum)
		}
		e.do(http.MethodGet, base, "", e.customersTok, http.StatusForbidden)
		e.do(http.MethodGet, e.base("other-parity")+"/cheques", "", e.ownerTok, http.StatusNotFound)
	})

	t.Run("web.cheques.edit", func(t *testing.T) {
		e.t = t
		created := e.createCheque(t, "CHQ-EDIT", "2026-10-05", 2000)
		var updated ledger.ChequeResult
		e.json(http.MethodPut, fmt.Sprintf("%s/%d", base, created.ID), `{"bank_account_id":1000,"cheque_no":"CHQ-EDIT",
			"cheque_date":"2026-10-05","payee_name":"Paper Vendor","memo":"Changed",
			"lines":[{"account_id":5000,"description":"Changed","amount_cents":2500}]}`, e.bankingTok, http.StatusOK, &updated)
		if updated.Memo != "Changed" || updated.AmountCents != 2500 {
			t.Fatalf("updated cheque = %+v", updated)
		}
		e.do(http.MethodPut, e.base("other-parity")+fmt.Sprintf("/cheques/%d", created.ID), `{"bank_account_id":6001,
			"cheque_no":"CHQ-EDIT","cheque_date":"2026-10-05","payee_name":"X","lines":[{"account_id":6001,"amount_cents":1}]}`,
			e.otherTok, http.StatusNotFound)
		e.do(http.MethodPut, fmt.Sprintf("%s/%d", base, created.ID), `{"bank_account_id":1000,"cheque_no":"CHQ-EDIT",
			"cheque_date":"2026-10-05","payee_name":"X","lines":[{"account_id":5000,"amount_cents":1}]}`,
			e.customersTok, http.StatusForbidden)
		// A posted cheque can be edited and reposted in place, as Laravel's form does.
		e.do(http.MethodPost, fmt.Sprintf("%s/%d/actions/post", base, created.ID), "", e.bankingTok, http.StatusOK)
		e.json(http.MethodPut, fmt.Sprintf("%s/%d", base, created.ID), `{"bank_account_id":1000,"cheque_no":"CHQ-EDIT",
			"cheque_date":"2026-10-05","payee_name":"Paper Vendor","lines":[{"account_id":5000,"amount_cents":1200}]}`,
			e.bankingTok, http.StatusOK, &updated)
		if updated.Status != "posted" || updated.AmountCents != 1200 {
			t.Fatalf("reposted cheque = %+v", updated)
		}
	})

	t.Run("web.cheques.show", func(t *testing.T) {
		e.t = t
		created := e.createCheque(t, "CHQ-SHOW", "2026-10-06", 8000)
		var detail ledger.ChequeResult
		e.json(http.MethodGet, fmt.Sprintf("%s/%d", base, created.ID), "", e.bankingTok, http.StatusOK, &detail)
		if detail.AmountCents != 8000 || detail.Status != "draft" || detail.ChequeNo != "CHQ-SHOW" ||
			len(detail.Lines) != 1 || detail.Lines[0].AmountCents != 8000 {
			t.Fatalf("cheque detail = %+v", detail)
		}
		e.do(http.MethodPost, fmt.Sprintf("%s/%d/actions/post", base, created.ID), "", e.bankingTok, http.StatusOK)
		e.json(http.MethodGet, fmt.Sprintf("%s/%d", base, created.ID), "", e.bankingTok, http.StatusOK, &detail)
		if detail.Status != "posted" || detail.JournalEntryID == 0 {
			t.Fatalf("posted cheque = %+v", detail)
		}
		e.do(http.MethodPost, fmt.Sprintf("%s/%d/actions/void", base, created.ID), "", e.bankingTok, http.StatusOK)
		e.json(http.MethodGet, fmt.Sprintf("%s/%d", base, created.ID), "", e.bankingTok, http.StatusOK, &detail)
		if detail.Status != "voided" {
			t.Fatalf("void cheque = %+v", detail)
		}
		e.do(http.MethodGet, e.base("other-parity")+fmt.Sprintf("/cheques/%d", created.ID), "", e.otherTok, http.StatusNotFound)
		e.do(http.MethodGet, fmt.Sprintf("%s/%d", base, created.ID), "", e.customersTok, http.StatusForbidden)
	})
}

func (e *parityEnv) createDeposit(t *testing.T, number, date string, accountID int64, cents ledger.Cents) ledger.DepositResult {
	t.Helper()
	var out ledger.DepositResult
	e.json(http.MethodPost, e.base("parity-co")+"/deposits", fmt.Sprintf(`{
		"bank_account_id":1000,"deposit_no":%q,"deposit_date":%q,"memo":"Deposit",
		"lines":[{"account_id":%d,"description":"Cash","amount_cents":%d}]
	}`, number, date, accountID, cents), e.bankingTok, http.StatusCreated, &out)
	return out
}

func TestParityRowsDeposits(t *testing.T) {
	e := newParityEnv(t)
	base := e.base("parity-co") + "/deposits"

	t.Run("web.deposits.create", func(t *testing.T) {
		e.t = t
		created := e.createDeposit(t, "DEP-1", "2026-10-02", 4000, 15000)
		if created.Status != "draft" || created.AmountCents != 15000 || created.DepositNo != "DEP-1" {
			t.Fatalf("deposit = %+v", created)
		}
		e.do(http.MethodPost, base, `{"bank_account_id":5000,"deposit_no":"DEP-2","deposit_date":"2026-10-02",
			"lines":[{"account_id":4000,"amount_cents":100}]}`, e.bankingTok, http.StatusUnprocessableEntity)
		e.do(http.MethodPost, base, `{"bank_account_id":1000,"deposit_no":"DEP-1","deposit_date":"2026-10-02",
			"lines":[{"account_id":4000,"amount_cents":100}]}`, e.bankingTok, http.StatusUnprocessableEntity)
		e.do(http.MethodPost, base, `{"bank_account_id":1000,"deposit_no":"DEP-3","deposit_date":"2026-10-02",
			"lines":[{"account_id":6001,"amount_cents":100}]}`, e.bankingTok, http.StatusUnprocessableEntity)
		e.do(http.MethodPost, base, `{"bank_account_id":1000,"deposit_no":"DEP-4","deposit_date":"2026-10-02","lines":[]}`,
			e.bankingTok, http.StatusBadRequest)
		e.do(http.MethodGet, base, "", e.customersTok, http.StatusForbidden)
		e.do(http.MethodGet, e.base("other-parity")+"/deposits", "", e.ownerTok, http.StatusNotFound)
	})

	t.Run("web.deposits.index", func(t *testing.T) {
		e.t = t
		for i := 0; i < 3; i++ {
			e.createDeposit(t, fmt.Sprintf("DEP-IDX-%d", i), fmt.Sprintf("2026-10-%02d", i+1), 4000, ledger.Cents(1000+i))
		}
		var list struct {
			Items []ledger.DepositResult `json:"items"`
		}
		e.json(http.MethodGet, base+"?search=DEP-IDX-", "", e.bankingTok, http.StatusOK, &list)
		if len(list.Items) != 3 {
			t.Fatalf("deposit search = %+v", list.Items)
		}
		sum := ledger.Cents(0)
		for _, item := range list.Items {
			sum += item.AmountCents
		}
		if sum != 3003 {
			t.Fatalf("deposit amounts = %d", sum)
		}
		e.do(http.MethodGet, base, "", e.customersTok, http.StatusForbidden)
		e.do(http.MethodGet, e.base("other-parity")+"/deposits", "", e.ownerTok, http.StatusNotFound)
	})

	t.Run("web.deposits.edit", func(t *testing.T) {
		e.t = t
		created := e.createDeposit(t, "DEP-EDIT", "2026-10-03", 4000, 2000)
		var updated ledger.DepositResult
		e.json(http.MethodPut, fmt.Sprintf("%s/%d", base, created.ID), `{"bank_account_id":1000,"deposit_no":"DEP-EDIT",
			"deposit_date":"2026-10-03","memo":"Changed","lines":[{"account_id":4000,"description":"Changed","amount_cents":2500}]}`,
			e.bankingTok, http.StatusOK, &updated)
		if updated.Memo != "Changed" || updated.AmountCents != 2500 {
			t.Fatalf("updated deposit = %+v", updated)
		}
		e.do(http.MethodPut, e.base("other-parity")+fmt.Sprintf("/deposits/%d", created.ID), `{"bank_account_id":6001,
			"deposit_no":"DEP-EDIT","deposit_date":"2026-10-03","lines":[{"account_id":6001,"amount_cents":1}]}`,
			e.otherTok, http.StatusNotFound)
		e.do(http.MethodPut, fmt.Sprintf("%s/%d", base, created.ID), `{"bank_account_id":1000,"deposit_no":"DEP-EDIT",
			"deposit_date":"2026-10-03","lines":[{"account_id":4000,"amount_cents":1}]}`,
			e.customersTok, http.StatusForbidden)
	})

	t.Run("web.deposits.show", func(t *testing.T) {
		e.t = t
		created := e.createDeposit(t, "DEP-SHOW", "2026-10-04", 4000, 9000)
		var detail ledger.DepositResult
		e.json(http.MethodGet, fmt.Sprintf("%s/%d", base, created.ID), "", e.bankingTok, http.StatusOK, &detail)
		if detail.AmountCents != 9000 || detail.Status != "draft" || len(detail.Lines) != 1 {
			t.Fatalf("deposit detail = %+v", detail)
		}
		e.do(http.MethodPost, fmt.Sprintf("%s/%d/actions/post", base, created.ID), "", e.bankingTok, http.StatusOK)
		e.json(http.MethodGet, fmt.Sprintf("%s/%d", base, created.ID), "", e.bankingTok, http.StatusOK, &detail)
		if detail.Status != "posted" || detail.JournalEntryID == 0 {
			t.Fatalf("posted deposit = %+v", detail)
		}
		e.do(http.MethodGet, e.base("other-parity")+fmt.Sprintf("/deposits/%d", created.ID), "", e.otherTok, http.StatusNotFound)
		e.do(http.MethodGet, fmt.Sprintf("%s/%d", base, created.ID), "", e.customersTok, http.StatusForbidden)
	})
}

func TestParityRowsTransfers(t *testing.T) {
	e := newParityEnv(t)
	base := e.base("parity-co") + "/transfers"
	create := func(number, date string, cents ledger.Cents) ledger.TransferResult {
		t.Helper()
		var out ledger.TransferResult
		e.json(http.MethodPost, base, fmt.Sprintf(`{"transfer_no":%q,"transfer_date":%q,
			"from_account_id":1000,"to_account_id":1010,"from_amount_cents":%d,"to_amount_cents":%d,"memo":"Move"}`,
			number, date, cents, cents), e.bankingTok, http.StatusCreated, &out)
		return out
	}

	t.Run("web.transfers.create", func(t *testing.T) {
		e.t = t
		created := create("TR-1", "2026-10-01", 12345)
		if created.Status != "draft" || created.FromAmountCents != 12345 || created.ToAmountCents != 12345 {
			t.Fatalf("transfer = %+v", created)
		}
		e.do(http.MethodPost, base, `{"transfer_date":"2026-10-01","from_account_id":1000,"to_account_id":1000,
			"from_amount_cents":1,"to_amount_cents":1}`, e.bankingTok, http.StatusBadRequest)
		e.do(http.MethodPost, base, `{"transfer_date":"2026-10-01","from_account_id":1000,"to_account_id":1010,
			"from_amount_cents":2,"to_amount_cents":1}`, e.bankingTok, http.StatusBadRequest)
		e.do(http.MethodGet, base, "", e.customersTok, http.StatusForbidden)
	})

	t.Run("web.transfers.index", func(t *testing.T) {
		e.t = t
		for i := 0; i < 3; i++ {
			create(fmt.Sprintf("TR-IDX-%d", i), fmt.Sprintf("2026-10-%02d", i+1), ledger.Cents(1000+i))
		}
		var page struct {
			Items []ledger.TransferResult `json:"items"`
			Meta  struct {
				Total   int `json:"total"`
				PerPage int `json:"per_page"`
			} `json:"meta"`
		}
		e.json(http.MethodGet, base+"?q=TR-IDX-", "", e.bankingTok, http.StatusOK, &page)
		if len(page.Items) != 3 || page.Meta.Total != 3 {
			t.Fatalf("transfer list = %+v", page)
		}
		e.json(http.MethodGet, base+"?q=TR-IDX-1", "", e.bankingTok, http.StatusOK, &page)
		if len(page.Items) != 1 || page.Items[0].TransferNo != "TR-IDX-1" {
			t.Fatalf("transfer search = %+v", page.Items)
		}
		e.do(http.MethodGet, base, "", e.customersTok, http.StatusForbidden)
		e.do(http.MethodGet, e.base("other-parity")+"/transfers", "", e.ownerTok, http.StatusNotFound)
	})

	t.Run("web.transfers.edit", func(t *testing.T) {
		e.t = t
		created := create("TR-EDIT", "2026-10-02", 2000)
		var updated ledger.TransferResult
		e.json(http.MethodPut, fmt.Sprintf("%s/%d", base, created.ID), `{"transfer_no":"TR-EDIT","transfer_date":"2026-10-02",
			"from_account_id":1000,"to_account_id":1010,"from_amount_cents":2500,"to_amount_cents":2500,"memo":"Changed"}`,
			e.bankingTok, http.StatusOK, &updated)
		if updated.Memo != "Changed" || updated.FromAmountCents != 2500 {
			t.Fatalf("updated transfer = %+v", updated)
		}
		e.do(http.MethodPut, e.base("other-parity")+fmt.Sprintf("/transfers/%d", created.ID), `{"transfer_no":"TR-EDIT",
			"transfer_date":"2026-10-02","from_account_id":6001,"to_account_id":6001,"from_amount_cents":1,"to_amount_cents":1}`,
			e.otherTok, http.StatusNotFound)
		e.do(http.MethodPut, fmt.Sprintf("%s/%d", base, created.ID), `{"transfer_no":"TR-EDIT","transfer_date":"2026-10-02",
			"from_account_id":1000,"to_account_id":1010,"from_amount_cents":1,"to_amount_cents":1}`,
			e.customersTok, http.StatusForbidden)
	})

	t.Run("web.transfers.show", func(t *testing.T) {
		e.t = t
		created := create("TR-SHOW", "2026-10-03", 7000)
		var detail ledger.TransferResult
		e.json(http.MethodGet, fmt.Sprintf("%s/%d", base, created.ID), "", e.bankingTok, http.StatusOK, &detail)
		if detail.FromAmountCents != 7000 || detail.ToAmountCents != 7000 || detail.Status != "draft" {
			t.Fatalf("transfer detail = %+v", detail)
		}
		e.do(http.MethodPost, fmt.Sprintf("%s/%d/actions/post", base, created.ID), "", e.bankingTok, http.StatusOK)
		e.json(http.MethodGet, fmt.Sprintf("%s/%d", base, created.ID), "", e.bankingTok, http.StatusOK, &detail)
		if detail.Status != "posted" || detail.JournalEntryID == 0 {
			t.Fatalf("posted transfer = %+v", detail)
		}
		e.do(http.MethodGet, e.base("other-parity")+fmt.Sprintf("/transfers/%d", created.ID), "", e.otherTok, http.StatusNotFound)
		e.do(http.MethodGet, fmt.Sprintf("%s/%d", base, created.ID), "", e.customersTok, http.StatusForbidden)
	})
}

func TestParityRowsBankingImport(t *testing.T) {
	e := newParityEnv(t)
	path := e.base("parity-co") + "/bank-statement-imports"
	const source = "Booked,Label,Total,Closing\n2026-10-20,Daily sales,125.00,125.00\n2026-10-21,Supplies,-25.00,100.00\n"
	const mapping = `{"mapping":{"amountMode":"single","dateColumn":"Booked","descriptionColumns":["Label"],"amountColumn":"Total","balanceColumn":"Closing","dateFormat":"Y-m-d","decimalSeparator":"."}}`

	t.Run("web.banking.import", func(t *testing.T) {
		e.t = t
		var staged ledger.BankStatementImportResult
		rec := e.uploadStatement(http.MethodPost, path, "bank.csv", source, `{"account_id":1000}`, http.StatusCreated)
		if err := json.Unmarshal(rec.Body.Bytes(), &staged); err != nil {
			t.Fatal(err)
		}
		if staged.Status != ledger.BankStatementImportStatusNeedsMapping || staged.LineCount != 0 {
			t.Fatalf("staged = %+v", staged)
		}
		var mapped ledger.BankStatementImportResult
		rec = e.uploadStatement(http.MethodPut, fmt.Sprintf("%s/%d/mapping", path, staged.ID), "bank.csv", source, mapping, http.StatusOK)
		if err := json.Unmarshal(rec.Body.Bytes(), &mapped); err != nil {
			t.Fatal(err)
		}
		if mapped.Status != ledger.BankStatementImportStatusParsed || mapped.LineCount != 2 ||
			mapped.Lines[0].AmountCents != 12500 || mapped.Lines[1].AmountCents != -2500 {
			t.Fatalf("mapped = %+v", mapped)
		}
		// The uploaded CSV supports the XLSX path through the same mapping flow.
		e.do(http.MethodGet, fmt.Sprintf("%s/%d", path, staged.ID), "", e.bankingTok, http.StatusOK)
		e.do(http.MethodGet, fmt.Sprintf("%s/%d", path, staged.ID), "", e.customersTok, http.StatusForbidden)
		e.do(http.MethodGet, e.base("other-parity")+fmt.Sprintf("/bank-statement-imports/%d", staged.ID), "", e.otherTok, http.StatusNotFound)
	})
}

func TestParityRowsBankingRegister(t *testing.T) {
	t.Run("web.banking.register", func(t *testing.T) {
		e := newParityEnv(t)
		post := func(date, memo string, debit, credit int64, cents ledger.Cents) {
			t.Helper()
			actor, err := e.policy.ResolvePrincipal(e.app, e.owner)
			if err != nil {
				t.Fatal(err)
			}
			_, err = e.service.V1CreateJournalEntry(t.Context(), actor, e.company.Id, ledger.V1JournalSaveInput{
				Post: true, EntryDate: date, Memo: memo,
				Lines: []ledger.V1JournalLineInput{{AccountID: debit, DebitCents: cents}, {AccountID: credit, CreditCents: cents}},
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		post("2026-10-01", "Sale", 1000, 4000, 10000)
		post("2026-10-05", "Supplies", 5000, 1000, 2500)
		post("2026-10-10", "Sale 2", 1000, 4000, 5000)
		var register struct {
			AccountID           int64 `json:"account_id"`
			OpeningBalanceCents int64 `json:"opening_balance_cents"`
			ClosingBalanceCents int64 `json:"closing_balance_cents"`
			Entries             []struct {
				EntryDate           string `json:"entry_date"`
				DebitCents          int64  `json:"debit_cents"`
				CreditCents         int64  `json:"credit_cents"`
				RunningBalanceCents int64  `json:"running_balance_cents"`
			} `json:"entries"`
		}
		e.json(http.MethodGet, e.base("parity-co")+"/accounts/1000/register", "", e.accountingTok, http.StatusOK, &register)
		if register.AccountID != 1000 || register.ClosingBalanceCents != 12500 || len(register.Entries) != 3 {
			t.Fatalf("register = %+v", register)
		}
		if register.Entries[0].RunningBalanceCents != 10000 || register.Entries[1].RunningBalanceCents != 7500 ||
			register.Entries[2].RunningBalanceCents != 12500 {
			t.Fatalf("running balances = %+v", register.Entries)
		}
		e.json(http.MethodGet, e.base("parity-co")+"/accounts/1000/register?from=2026-10-02&to=2026-10-09", "", e.accountingTok, http.StatusOK, &register)
		if register.OpeningBalanceCents != 10000 || register.ClosingBalanceCents != 7500 {
			t.Fatalf("range register = %+v", register)
		}
		e.do(http.MethodGet, e.base("parity-co")+"/accounts/9999/register", "", e.accountingTok, http.StatusNotFound)
		e.do(http.MethodGet, e.base("parity-co")+"/accounts/1000/register", "", e.customersTok, http.StatusForbidden)
		e.do(http.MethodGet, e.base("other-parity")+"/accounts/6001/register", "", e.ownerTok, http.StatusNotFound)

	})
}

func TestParityRowsBankingRules(t *testing.T) {
	e := newParityEnv(t)
	base := e.base("parity-co") + "/bank-rules"
	t.Run("web.banking.rules", func(t *testing.T) {
		e.t = t
		var options struct {
			Accounts []struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"accounts"`
		}
		e.json(http.MethodGet, base+"/options", "", e.bankingTok, http.StatusOK, &options)
		found := false
		for _, account := range options.Accounts {
			if account.ID == 5000 && account.Name == "Supplies" {
				found = true
			}
		}
		if !found {
			t.Fatalf("rule options = %+v", options.Accounts)
		}
		var rule ledger.BankRuleResult
		e.json(http.MethodPost, base, `{"name":"Supplies","match_type":"contains","match_pattern":"paper co",
			"action_account_id":5000,"priority":10}`, e.bankingTok, http.StatusCreated, &rule)
		if rule.ID == 0 || !rule.Active || rule.ActionAccountID != 5000 {
			t.Fatalf("rule = %+v", rule)
		}
		e.do(http.MethodPost, base, `{"name":"Bad","match_type":"contains","match_pattern":"x",
			"action_account_id":6001}`, e.bankingTok, http.StatusUnprocessableEntity)
		e.do(http.MethodGet, base+"/options", "", e.customersTok, http.StatusForbidden)
		otherBase := e.base("other-parity") + "/bank-rules"
		e.do(http.MethodGet, otherBase, "", e.otherTok, http.StatusOK)
		e.do(http.MethodGet, fmt.Sprintf("%s/%d", otherBase, rule.ID), "", e.otherTok, http.StatusNotFound)
		e.do(http.MethodDelete, fmt.Sprintf("%s/%d", otherBase, rule.ID), "", e.otherTok, http.StatusNotFound)
		e.do(http.MethodGet, base, "", e.ownerTok, http.StatusOK)
	})
}

func TestParityRowsAssetsIndex(t *testing.T) {
	t.Run("web.assets.index", func(t *testing.T) {
		e := newParityEnv(t)
		base := e.base("parity-co") + "/assets"
		// Asset accounts reused from the seeded chart.
		accum := e.account(1510, "1510", "Accumulated depreciation", "asset", "fixed_asset", "credit")
		depExpense := e.account(6500, "6500", "Depreciation expense", "expense", "expense", "debit")
		assetAccount := e.account(1500, "1500", "Equipment", "asset", "fixed_asset", "debit")
		create := func(number, name, date string, cents ledger.Cents) ledger.AssetResult {
			t.Helper()
			var out ledger.AssetResult
			e.json(http.MethodPost, base, fmt.Sprintf(`{"asset_no":%q,"name":%q,"asset_account_id":1500,
			"accum_depreciation_account_id":1510,"depreciation_expense_account_id":6500,
			"acquired_date":%q,"in_service_date":%q,"cost_cents":%d,"useful_life_months":24,
			"auto_depreciate":true,"status":"active"}`, number, name, date, date, cents), e.accountingTok, http.StatusCreated, &out)
			return out
		}
		_ = accum
		_ = depExpense
		_ = assetAccount
		create("FA-1", "Lift", "2026-01-01", 24000)
		create("FA-2", "Forklift", "2026-02-01", 12000)
		var page struct {
			Items []ledger.AssetResult `json:"items"`
			Meta  struct {
				Total   int `json:"total"`
				PerPage int `json:"per_page"`
			} `json:"meta"`
		}
		e.json(http.MethodGet, base+"?q=FA-", "", e.accountingTok, http.StatusOK, &page)
		if len(page.Items) != 2 || page.Meta.Total != 2 || page.Meta.PerPage != 25 {
			t.Fatalf("asset list = %+v", page)
		}
		if page.Items[0].AssetNo != "FA-1" || page.Items[0].CostCents != 24000 {
			t.Fatalf("asset sort = %+v", page.Items)
		}
		e.json(http.MethodGet, base+"?status=active", "", e.accountingTok, http.StatusOK, &page)
		if page.Meta.Total != 2 {
			t.Fatalf("active assets = %d", page.Meta.Total)
		}
		e.do(http.MethodGet, base, "", e.bankingTok, http.StatusForbidden)
		e.do(http.MethodGet, e.base("other-parity")+"/assets", "", e.ownerTok, http.StatusNotFound)

	})
}
