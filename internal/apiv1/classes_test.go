package apiv1

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
)

func TestClassesListIsReadOnlyAndCompanyScoped(t *testing.T) {
	a := newAPITest(t)
	other := a.createCompany("second")
	a.createMember(other.Id, "second-owner", auth.RoleOwner, access.New())
	for id, name := range map[int]string{51: "West", 52: "East"} {
		a.save(ledger.CollectionClassifications, map[string]any{"public_id": id, "company": a.company.Id, "name": name, "is_active": id == 51})
	}
	a.save(ledger.CollectionClassifications, map[string]any{"public_id": 90, "company": other.Id, "name": "West other", "is_active": true})
	key := a.issue(a.path, a.token, `["classes:read"]`).Plaintext

	list := func(query string) string {
		t.Helper()
		rows := readData[[]classResource](t, a.request(http.MethodGet, "/api/v1/classes"+query, key, "", "", http.StatusOK))
		raw, err := json.Marshal(rows)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	east, west := `{"id":52,"name":"East","is_active":false}`, `{"id":51,"name":"West","is_active":true}`
	for query, want := range map[string]string{
		"": "[" + east + "," + west + "]", "?search=wes": "[" + west + "]", "?sort=id&direction=asc": "[" + west + "," + east + "]",
	} {
		if got := list(query); got != want {
			t.Errorf("list %q = %s, want %s", query, got, want)
		}
	}
	if got := readData[classResource](t, a.request(http.MethodGet, "/api/v1/classes/51", key, "", "", http.StatusOK)); got.Name != "West" {
		t.Errorf("show = %+v", got)
	}
	a.request(http.MethodGet, "/api/v1/classes/90", key, "", "", http.StatusNotFound)
	a.request(http.MethodGet, "/api/v1/classes", a.issue(a.path, a.token, `["deposits:write"]`).Plaintext, "", "", http.StatusForbidden)
}

func TestDepositLineClass(t *testing.T) {
	a := newAPITest(t)
	other := a.createCompany("second")
	key := a.issue(a.path, a.token, `["deposits:write"]`).Plaintext
	a.bankRecAccount(a.company.Id, 201, "1000", "Chequing", "asset", "bank", "debit", "")
	a.bankRecAccount(a.company.Id, 204, "4000", "Sales", "income", "income", "credit", "")
	a.bankRecAccount(a.company.Id, 202, "1010", "US Bank", "asset", "bank", "debit", "USD")
	if _, err := ledger.UpsertExchangeRate(a.app, ledger.ExchangeRateWriteInput{
		BaseCode: "USD", QuoteCode: "CAD", Rate: "2", RateDate: "2026-05-01", Source: ledger.ExchangeRateSourceAPI,
	}); err != nil {
		t.Fatal(err)
	}
	class := a.save(ledger.CollectionClassifications, map[string]any{"public_id": 51, "company": a.company.Id, "name": "Network", "is_active": true})
	a.save(ledger.CollectionClassifications, map[string]any{"public_id": 90, "company": other.Id, "name": "Other", "is_active": true})

	for bank, wantCredit := range map[int]int64{201: 300, 202: 600} {
		t.Run(itoa(int64(bank)), func(t *testing.T) { testDepositLineClass(t, a, key, class.Id, bank, wantCredit) })
	}
}

func testDepositLineClass(t *testing.T, a *apiTest, key, classID string, bank int, wantCredit int64) {
	body := func(line string) string {
		return fmt.Sprintf(`{"bank_account_id":%d,"deposit_date":"2026-05-20","lines":[{"account_id":204,"amount_cents":300%s},{"account_id":204,"amount_cents":200}]}`, bank, line)
	}
	// The first line and its journal line hold the class; nothing else does.
	check := func(step string, deposit depositResource, want bool) {
		t.Helper()
		got := deposit.Lines[0].ClassID
		if (got != nil && *got == 51) != want || deposit.Lines[1].ClassID != nil {
			t.Errorf("%s: line classes = %v, %v", step, got, deposit.Lines[1].ClassID)
		}
		entry, err := a.app.FindFirstRecordByData("journal_entries", "public_id", *deposit.JournalEntryID)
		if err != nil {
			t.Fatal(err)
		}
		tagged, err := a.app.FindRecordsByFilter("journal_lines", "journal_entry = {:entry} && class = {:class}", "", 0, 0, dbx.Params{"entry": entry.Id, "class": classID})
		if err != nil {
			t.Fatal(err)
		}
		if want && (len(tagged) != 1 || tagged[0].GetInt64("credit_cents") != wantCredit) || !want && len(tagged) != 0 {
			t.Errorf("%s: tagged journal lines = %d", step, len(tagged))
		}
	}

	created := readData[depositResource](t, a.request(http.MethodPost, depositsURL, key, "", body(""), http.StatusCreated))
	check("created without a class", created, false)
	path := depositsURL + "/" + itoa(created.ID)
	check("tagged after posting", readData[depositResource](t, a.request(http.MethodPatch, path, key, "", body(`,"class_id":51`), http.StatusOK)), true)
	check("read back", readData[depositResource](t, a.request(http.MethodGet, path, key, "", "", http.StatusOK)), true)

	for _, bad := range []string{`"nope"`, "90", "999"} {
		a.request(http.MethodPatch, path, key, "", body(`,"class_id":`+bad), http.StatusUnprocessableEntity)
	}
	a.request(http.MethodPost, depositsURL, key, "",
		`{"bank_account_id":201,"deposit_date":"2026-05-20","lines":[{"customer_receipt_id":1,"class_id":51}]}`, http.StatusUnprocessableEntity)
	check("kept after refused edits", readData[depositResource](t, a.request(http.MethodGet, path, key, "", "", http.StatusOK)), true)

	check("cleared by null", readData[depositResource](t, a.request(http.MethodPatch, path, key, "", body(`,"class_id":null`), http.StatusOK)), false)
}

func TestChequeLineClass(t *testing.T) {
	a := newAPITest(t)
	other := a.createCompany("second")
	key := a.issue(a.path, a.token, `["cheques:write"]`).Plaintext
	a.bankRecAccount(a.company.Id, 201, "1000", "Chequing", "asset", "bank", "debit", "")
	a.bankRecAccount(a.company.Id, 205, "5000", "Supplies", "expense", "expense", "debit", "")
	class := a.save(ledger.CollectionClassifications, map[string]any{"public_id": 51, "company": a.company.Id, "name": "Network", "is_active": true})
	a.save(ledger.CollectionClassifications, map[string]any{"public_id": 90, "company": other.Id, "name": "Other", "is_active": true})

	body := func(line string) string {
		return `{"bank_account_id":201,"cheque_no":"77","payee_name":"Office","cheque_date":"2026-05-20","lines":[{"account_id":205,"amount_cents":300` + line + `},{"account_id":205,"amount_cents":200}]}`
	}
	check := func(step string, cheque chequeResource, want bool) {
		t.Helper()
		got := cheque.Lines[0].ClassID
		if (got != nil && *got == 51) != want || cheque.Lines[1].ClassID != nil {
			t.Errorf("%s: line classes = %v, %v", step, got, cheque.Lines[1].ClassID)
		}
		entry, err := a.app.FindFirstRecordByData("journal_entries", "public_id", *cheque.JournalEntryID)
		if err != nil {
			t.Fatal(err)
		}
		tagged, err := a.app.FindRecordsByFilter("journal_lines", "journal_entry = {:entry} && class = {:class}", "", 0, 0, dbx.Params{"entry": entry.Id, "class": class.Id})
		if err != nil {
			t.Fatal(err)
		}
		if want && (len(tagged) != 1 || tagged[0].GetInt64("debit_cents") != 300) || !want && len(tagged) != 0 {
			t.Errorf("%s: tagged journal lines = %d", step, len(tagged))
		}
	}

	created := readData[chequeResource](t, a.request(http.MethodPost, "/api/v1/cheques", key, "", body(`,"class_id":51`), http.StatusCreated))
	check("created with a class", created, true)
	path := "/api/v1/cheques/" + itoa(created.ID)
	for _, bad := range []string{`"nope"`, "90", "999"} {
		w := a.request(http.MethodPatch, path, key, "", body(`,"class_id":`+bad), http.StatusUnprocessableEntity)
		if !strings.Contains(w.Body.String(), "lines.0.class_id") {
			t.Errorf("class_id %s: %s", bad, w.Body.String())
		}
	}
	check("kept after refused edits", readData[chequeResource](t, a.request(http.MethodGet, path, key, "", "", http.StatusOK)), true)
	check("cleared when left out", readData[chequeResource](t, a.request(http.MethodPatch, path, key, "", body(""), http.StatusOK)), false)
	check("tagged after posting", readData[chequeResource](t, a.request(http.MethodPatch, path, key, "", body(`,"class_id":51`), http.StatusOK)), true)
}
