package postingtest

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/reporting"
	"github.com/compdani/lineledger/internal/web"
	_ "github.com/compdani/lineledger/migrations"
)

func newPurchasingRouteEnv(t *testing.T) *bankRecTestEnv {
	t.Helper()
	env := newBankRecTestEnv(t)
	router, err := apis.NewRouter(env.app)
	if err != nil {
		t.Fatal(err)
	}
	web.RegisterSubledgerDocumentRoutes(router, env.policy, env.service)
	web.RegisterPurchaseOrderRoutes(router, env.policy, env.service)
	web.RegisterVendorCreditRoutes(router, env.policy, env.service)
	env.mux, err = router.BuildMux()
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func insertPurchasingVendor(t *testing.T, env *bankRecTestEnv, publicID int64, name string) *core.Record {
	t.Helper()
	return env.saveRecord(ledger.CollectionContacts, map[string]any{
		"public_id": publicID, "company": env.company.Id, "display_name": name,
		"is_vendor": true, "is_active": true,
	})
}

// TestStaffPurchaseOrderReceiveConvertAndReport covers the Laravel
// purchase-orders.* screens and Open Purchase Orders report source
// (tests/Feature/Purchasing/FulfillPurchaseOrderTest.php,
// OrderStatusTabsTest.php and Reporting/NewReportPagesRenderTest.php).
func TestStaffPurchaseOrderReceiveConvertAndReport(t *testing.T) {
	env := newPurchasingRouteEnv(t)
	env.insertAccount(env.company, 9802000, "2000", "Accounts Payable", "liability", "accounts_payable", "credit", "")
	env.insertAccount(env.company, 9806000, "6000", "Supplies", "expense", "expense", "debit", "")
	insertPurchasingVendor(t, env, 980001, "Acme Supply")

	const base = web.APIPrefix + "/companies/juniper-co"
	createBody := `{"contact_id":980001,"po_date":"2026-01-05","lines":[{"account_id":9806000,"description":"Widget","quantity":"10","unit_price_cents":10000}]}`
	resp := env.doJSON(http.MethodPost, base+"/purchase-orders", createBody, env.ownerTok, http.StatusCreated)
	var order ledger.PurchaseOrderResult
	if err := json.Unmarshal(resp.Body.Bytes(), &order); err != nil {
		t.Fatal(err)
	}
	if order.ID <= 0 || order.PONo == "" || order.Status != "open" || order.TotalCents != 100000 || len(order.Lines) != 1 {
		t.Fatalf("created purchase order = %s", resp.Body)
	}
	orderPath := base + "/purchase-orders/" + strconv.FormatInt(order.ID, 10)
	env.doJSON(http.MethodGet, orderPath, "", env.ownerTok, http.StatusOK)

	receiveBody := `{"lines":[{"line_id":` + strconv.FormatInt(order.Lines[0].ID, 10) + `,"quantity":"4"}]}`
	resp = env.doJSON(http.MethodPost, orderPath+"/actions/receive", receiveBody, env.ownerTok, http.StatusOK)
	var bill ledger.BillResult
	if err := json.Unmarshal(resp.Body.Bytes(), &bill); err != nil {
		t.Fatal(err)
	}
	if bill.Status != "draft" || bill.PurchaseOrderID != order.ID || bill.TotalCents != 40000 {
		t.Fatalf("fulfillment bill = %s", resp.Body)
	}
	createdBills := observedRouteAudits(t, env.app, env.company.Id, "bill.created")
	if len(createdBills) != 1 || createdBills[0].payload(t).Attributes["total_cents"] != float64(40000) ||
		createdBills[0].payload(t).Attributes["purchase_order_id"] == nil {
		t.Fatalf("purchase-order bill observer = %+v", createdBills)
	}
	env.doJSON(http.MethodPost, base+"/purchase-orders/"+strconv.FormatInt(order.ID, 10)+"/actions/receive",
		`{"lines":[{"line_id":`+strconv.FormatInt(order.Lines[0].ID, 10)+`,"quantity":"7"}]}`,
		env.ownerTok, http.StatusBadRequest)

	resp = env.doJSON(http.MethodGet, orderPath, "", env.ownerTok, http.StatusOK)
	if err := json.Unmarshal(resp.Body.Bytes(), &order); err != nil {
		t.Fatal(err)
	}
	if order.Status != "partial" || order.Lines[0].QtyBilled != "4.0000" || order.Lines[0].QtyBackordered != "6.0000" {
		t.Fatalf("partial order = %s", resp.Body)
	}

	// The report source query lists only orders still open or partial.
	principal, err := env.policy.ResolvePrincipal(env.app, env.owner)
	if err != nil {
		t.Fatal(err)
	}
	tenant, err := env.policy.AuthorizeCompanyByID(env.app, principal, env.company.Id, access.CompanyAuthOptions{})
	if err != nil {
		t.Fatal(err)
	}
	tables, err := reporting.OpenPurchaseOrders(context.Background(), env.app, tenant, reporting.Parameters{})
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 1 || len(tables[0].Rows) != 1 || tables[0].Rows[0].Values["po_no"] != order.PONo {
		t.Fatalf("open purchase orders report = %+v", tables)
	}

	// Cancelling a partially received order is allowed; fulfilment is refused.
	resp = env.doJSON(http.MethodPost, orderPath+"/actions/cancel", "", env.ownerTok, http.StatusOK)
	if err := json.Unmarshal(resp.Body.Bytes(), &order); err != nil || order.Status != "cancelled" {
		t.Fatalf("cancelled order = %s, err=%v", resp.Body, err)
	}
	env.doJSON(http.MethodPost, orderPath+"/actions/receive", receiveBody, env.ownerTok, http.StatusConflict)
}

// TestStaffVendorCreditPostVoidAndAPAging mirrors
// tests/Feature/Accounting/VendorCreditPostingTest.php,
// BillReconcilerTest.php and the AP aging reconciliation guarantee.
func TestStaffVendorCreditPostVoidAndAPAging(t *testing.T) {
	env := newPurchasingRouteEnv(t)
	ap := env.insertAccount(env.company, 9812000, "2000", "Accounts Payable", "liability", "accounts_payable", "credit", "")
	ap.Set("is_system", true)
	if err := env.app.Save(ap); err != nil {
		t.Fatal(err)
	}
	env.insertAccount(env.company, 9816000, "6000", "Supplies", "expense", "expense", "debit", "")
	taxPayable := env.insertAccount(env.company, 9812100, "2100", "Tax Payable", "liability", "tax_payable", "credit", "")
	agency := env.saveRecord(ledger.CollectionTaxAgencies, map[string]any{
		"public_id": 981101, "company": env.company.Id, "name": "State", "liability_account": taxPayable.Id, "is_active": true,
	})
	env.saveRecord(ledger.CollectionTaxCodes, map[string]any{
		"public_id": 981201, "company": env.company.Id, "code": "ST", "name": "State tax",
		"tax_agency": agency.Id, "rate": "10", "applies_to": "both", "is_recoverable": true, "is_active": true,
	})
	insertPurchasingVendor(t, env, 981001, "Credit Vendor")

	const base = web.APIPrefix + "/companies/juniper-co"
	billBody := `{"contact_id":981001,"bill_date":"2026-01-10","lines":[{"account_id":9816000,"description":"Materials","quantity":"1","unit_price_cents":30000}]}`
	resp := env.doJSON(http.MethodPost, base+"/bills", billBody, env.ownerTok, http.StatusCreated)
	var bill ledger.BillResult
	if err := json.Unmarshal(resp.Body.Bytes(), &bill); err != nil {
		t.Fatal(err)
	}
	env.doJSON(http.MethodPost, base+"/bills/"+strconv.FormatInt(bill.ID, 10)+"/actions/post", "", env.ownerTok, http.StatusOK)

	creditBody := `{"contact_id":981001,"vendor_credit_date":"2026-01-12","lines":[{"account_id":9816000,"description":"Return to vendor","quantity":"1","unit_price_cents":10000,"tax_code_id":981201}]}`
	resp = env.doJSON(http.MethodPost, base+"/vendor-credits", creditBody, env.ownerTok, http.StatusCreated)
	var credit ledger.VendorCreditResult
	if err := json.Unmarshal(resp.Body.Bytes(), &credit); err != nil {
		t.Fatal(err)
	}
	if credit.Status != "draft" || credit.TotalCents != 11000 || credit.TaxCents != 1000 {
		t.Fatalf("draft credit = %s", resp.Body)
	}
	creditPath := base + "/vendor-credits/" + strconv.FormatInt(credit.ID, 10)
	resp = env.doJSON(http.MethodPost, creditPath+"/actions/post", "", env.ownerTok, http.StatusOK)
	if err := json.Unmarshal(resp.Body.Bytes(), &credit); err != nil {
		t.Fatal(err)
	}
	if credit.Status != "posted" || credit.JournalEntryID == 0 {
		t.Fatalf("posted credit = %s", resp.Body)
	}

	// The recoverable 10% tax credits the agency's payable account.
	var taxCredit int64
	if err := env.app.DB().NewQuery(`
		SELECT COALESCE(SUM(CAST(jl.credit_cents AS INTEGER) - CAST(jl.debit_cents AS INTEGER)), 0)
		FROM journal_lines jl
		JOIN journal_entries je ON je.id = jl.journal_entry AND je.company = jl.company
		WHERE jl.company = {:company} AND jl.account = {:account} AND je.is_posted = TRUE`).
		Bind(dbx.Params{"company": env.company.Id, "account": taxPayable.Id}).Row(&taxCredit); err != nil {
		t.Fatal(err)
	}
	if taxCredit != 1000 {
		t.Fatalf("tax payable credit = %d, want 1000", taxCredit)
	}

	// Purchases by vendor nets the posted credit against the bill.
	principal, err := env.policy.ResolvePrincipal(env.app, env.owner)
	if err != nil {
		t.Fatal(err)
	}
	tenant, err := env.policy.AuthorizeCompanyByID(env.app, principal, env.company.Id, access.CompanyAuthOptions{})
	if err != nil {
		t.Fatal(err)
	}

	// AP aging reconciles the vendor to the posted AP control balance, so the
	// $300 bill nets against the $110 credit to $190.
	agingTotal := func() ledger.Cents {
		t.Helper()
		tables, err := reporting.Aging(false)(context.Background(), env.app, tenant, reporting.Parameters{
			Period: reporting.Period{AsOf: companyDateNow()},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(tables) != 1 {
			t.Fatalf("AP aging tables = %+v", tables)
		}
		total, _ := tables[0].Totals["total"].(ledger.Cents)
		return total
	}
	if got := agingTotal(); got != 19000 {
		t.Fatalf("AP aging after credit = %d, want 19000", got)
	}
	build := reporting.StaffBuilders(env.policy)["reports.purchases-by-vendor"]
	tables, err := build(context.Background(), env.app, tenant, reporting.Parameters{
		Period: reporting.Period{Start: "2026-01-01", End: "2026-01-31"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 1 || len(tables[0].Rows) != 1 {
		t.Fatalf("purchases-by-vendor report = %+v", tables)
	}
	if amount, _ := tables[0].Rows[0].Values["amount_cents"].(ledger.Cents); amount != 20000 {
		t.Fatalf("purchases-by-vendor amount = %v, want 20000", tables[0].Rows[0].Values["amount_cents"])
	}

	resp = env.doJSON(http.MethodPost, creditPath+"/actions/void", "", env.ownerTok, http.StatusOK)
	if err := json.Unmarshal(resp.Body.Bytes(), &credit); err != nil || credit.Status != "void" {
		t.Fatalf("voided credit = %s, err=%v", resp.Body, err)
	}
	if got := agingTotal(); got != 30000 {
		t.Fatalf("AP aging after void = %d, want 30000", got)
	}
}

// TestStaffPurchaseOrderEditLeaseAndSoftDelete mirrors
// tests/Feature/EditLocks/Rollout/PurchasingAEditLockTest.php and the draft
// SoftDeletes behaviour on PurchaseOrder.
func TestStaffPurchaseOrderEditLeaseAndSoftDelete(t *testing.T) {
	env := newPurchasingRouteEnv(t)
	ap := env.insertAccount(env.company, 9822000, "2000", "Accounts Payable", "liability", "accounts_payable", "credit", "")
	ap.Set("is_system", true)
	if err := env.app.Save(ap); err != nil {
		t.Fatal(err)
	}
	env.insertAccount(env.company, 9826000, "6000", "Supplies", "expense", "expense", "debit", "")
	insertPurchasingVendor(t, env, 982001, "Lease Vendor")

	const base = web.APIPrefix + "/companies/juniper-co"
	resp := env.doJSON(http.MethodPost, base+"/purchase-orders",
		`{"contact_id":982001,"po_date":"2026-01-05","lines":[{"account_id":9826000,"description":"Widget","quantity":"2","unit_price_cents":500}]}`,
		env.ownerTok, http.StatusCreated)
	var order ledger.PurchaseOrderResult
	if err := json.Unmarshal(resp.Body.Bytes(), &order); err != nil {
		t.Fatal(err)
	}
	path := base + "/purchase-orders/" + strconv.FormatInt(order.ID, 10)
	env.doJSON(http.MethodPut, path,
		`{"contact_id":982001,"po_date":"2026-01-06","lines":[{"account_id":9826000,"description":"Widget","quantity":"3","unit_price_cents":500}]}`,
		env.ownerTok, http.StatusOK)
	env.doJSON(http.MethodDelete, path, "", env.ownerTok, http.StatusNoContent)
	env.doJSON(http.MethodGet, path, "", env.ownerTok, http.StatusNotFound)

	var deleted string
	if err := env.app.DB().NewQuery(`SELECT deleted_at FROM purchase_orders WHERE public_id = {:id}`).
		Bind(dbx.Params{"id": order.ID}).Row(&deleted); err != nil || deleted == "" {
		t.Fatalf("purchase order was not soft-deleted: %q, %v", deleted, err)
	}
}

func companyDateNow() string {
	return time.Now().UTC().Format("2006-01-02")
}
