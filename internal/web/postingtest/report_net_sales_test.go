package postingtest

import (
	"encoding/json"
	"net/http"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/reporting"
	"github.com/compdani/lineledger/internal/web"
)

// A whole-invoice discount is not income, so sales reports leave it out, split
// over the lines it was given on.
func TestSalesReportsTakeOffTheInvoiceDiscount(t *testing.T) {
	env, _ := newSettlementFixture(t)
	router, err := apis.NewRouter(env.app)
	if err != nil {
		t.Fatal(err)
	}
	web.RegisterSubledgerDocumentRoutes(router, env.policy, env.service)
	web.RegisterReportingRoutes(router, env.policy)
	if env.mux, err = router.BuildMux(); err != nil {
		t.Fatal(err)
	}
	env.insertAccount(env.company, 4100, "4100", "Discounts", "income", "income", "credit", "")
	env.saveRecord(ledger.CollectionClassifications, map[string]any{"company": env.company.Id, "public_id": 21, "name": "Service", "is_active": true})
	settledTestPost(t, env, "invoices", `{"contact_id":21,"invoice_date":"2026-01-01","due_date":"2026-02-01","document_discount_pct":"10","lines":[
		{"account_id":4000,"quantity":"1","unit_price_cents":6000,"class_id":21},{"account_id":4000,"quantity":"1","unit_price_cents":4000}]}`)
	for path, want := range map[string]float64{
		"sales-by-customer?start=2026-01-01&end=2026-01-31":          9000,
		"sales-by-customer?start=2026-01-01&end=2026-01-31&class=21": 5400,
		"sales-by-customer-detail?start=2026-01-01&end=2026-01-31":   9000,
	} {
		body := env.doJSON(http.MethodGet, settledTestBase+"/reports/"+path, "", env.ownerTok, http.StatusOK).Body.Bytes()
		var result reporting.Result
		if err := json.Unmarshal(body, &result); err != nil {
			t.Fatal(err)
		}
		if got := result.Tables[0].Totals["amount_cents"]; got != want {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
}

// Money a customer paid ahead comes off what the portal says they owe.
func TestPortalTotalDueTakesOffCredit(t *testing.T) {
	e := newParityEnv(t)
	token := enrollPortalToken(t, e.app, auth.AudienceCustomer, e.company.Id, "6001", "acme@example.test", "Acme Customer", e.owner.Id)
	invoice := e.createInvoice(t, "PORTAL-1", "2026-01-10", 4000, 10000, 0)
	e.do(http.MethodPost, e.base("parity-co")+"/invoices/"+jsonID(invoice.ID)+"/actions/post", "", e.ownerTok, http.StatusOK)
	memo := struct{ ID int64 }{}
	e.json(http.MethodPost, e.base("parity-co")+"/credit-memos",
		`{"contact_id":6001,"credit_memo_date":"2026-01-12","lines":[{"account_id":4000,"quantity":"1","unit_price_cents":2500}]}`, e.ownerTok, http.StatusCreated, &memo)
	e.do(http.MethodPost, e.base("parity-co")+"/credit-memos/"+jsonID(memo.ID)+"/actions/post", "", e.ownerTok, http.StatusOK)

	var list struct {
		Totals []struct {
			Open   int64 `json:"open_cents"`
			Credit int64 `json:"credit_cents"`
			Due    int64 `json:"total_due_cents"`
		} `json:"totals"`
		Due int64 `json:"total_due_cents"`
	}
	e.json(http.MethodGet, web.APIPrefix+"/portal/customer/parity-co/invoices", "", token, http.StatusOK, &list)
	if len(list.Totals) != 1 || list.Totals[0].Open != 10000 || list.Totals[0].Credit != 2500 || list.Totals[0].Due != 7500 || list.Due != 7500 {
		t.Fatalf("portal totals = %+v", list)
	}
}
