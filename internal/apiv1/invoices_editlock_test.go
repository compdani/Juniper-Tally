package apiv1

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/editlock"
	"github.com/compdani/lineledger/internal/ledger"
)

// TestInvoiceMachineWritesRespectStaffLease covers REST v1 invoice update,
// post, and delete: a live staff lease refuses each with 423 and Retry-After.
// Create is not guarded. A missing or cross-tenant id stays 404.
func TestInvoiceMachineWritesRespectStaffLease(t *testing.T) {
	a := newAPITest(t)
	writer := a.issue(a.path, a.token, `["invoices:write"]`)
	customer := setupInvoiceBooks(t, a)
	other := a.createCompany("second")
	_, otherToken := a.createMember(other.Id, "second-owner", auth.RoleOwner, access.New())
	foreign := a.issue("/api/lineledger/companies/second/api-keys", otherToken, `["invoices:write"]`)

	created := readData[invoiceResource](t, a.request(http.MethodPost, "/api/v1/invoices", writer.Plaintext, "",
		invoiceBody("INV-LOCK", customer.GetInt("public_id"), false), http.StatusCreated))
	row := bankingRecord(t, a, ledger.CollectionInvoices, created.ID)
	path := "/api/v1/invoices/" + itoa(created.ID)
	token := leaseStaffRecord(t, a, editlock.ResourceInvoices, row.Id, "invoice")
	version := leaseVersion(t, a, row.Id)
	const message = "This invoice is being edited by someone else in LineLedger. Try again shortly."
	renamed := `{"contact_id":501,"invoice_date":"2026-05-02","due_date":"2026-06-01","customer_po":"PO-LOCK","memo":"Held","lines":[{"account_id":4000,"description":"Work","quantity":"2","unit_price_cents":10000}]}`

	a.request(http.MethodGet, path, writer.Plaintext, "", "", http.StatusOK)
	for _, method := range []string{http.MethodPut, http.MethodPatch} {
		assertMachineLocked(t, a, method, path, writer.Plaintext, renamed, message, token)
		a.request(method, path, foreign.Plaintext, "", renamed, http.StatusNotFound)
	}
	assertMachineLocked(t, a, http.MethodPost, path+"/post", writer.Plaintext, "", message, token)
	a.request(http.MethodPost, path+"/post", foreign.Plaintext, "", "", http.StatusNotFound)
	assertMachineLocked(t, a, http.MethodDelete, path, writer.Plaintext, "", message, token)
	a.request(http.MethodDelete, path, foreign.Plaintext, "", "", http.StatusNotFound)

	// A held lease refuses before body validation.
	assertMachineLocked(t, a, http.MethodPatch, path, writer.Plaintext, `{"contact_id":0}`, message, token)
	if got := leaseVersion(t, a, row.Id); got != version {
		t.Fatalf("refused invoice write moved version %q -> %q", version, got)
	}
	current := readData[invoiceResource](t, a.request(http.MethodGet, path, writer.Plaintext, "", "", http.StatusOK))
	if current.Status != "draft" || current.CustomerPO == nil || *current.CustomerPO != "PO-100" || current.TotalCents != 25000 {
		t.Fatalf("refused invoice changed: %+v", current)
	}

	beforeMissing := editLockCount(t, a)
	a.request(http.MethodPatch, "/api/v1/invoices/999999", writer.Plaintext, "", renamed, http.StatusNotFound)
	a.request(http.MethodPost, "/api/v1/invoices/not-a-number/post", writer.Plaintext, "", "", http.StatusNotFound)
	a.request(http.MethodDelete, "/api/v1/invoices/not-a-number", writer.Plaintext, "", "", http.StatusNotFound)
	if editLockCount(t, a) != beforeMissing {
		t.Fatal("missing invoice lookup created or removed a lease")
	}

	extra := readData[invoiceResource](t, a.request(http.MethodPost, "/api/v1/invoices", writer.Plaintext, "",
		invoiceBody("INV-LOCK-2", customer.GetInt("public_id"), false), http.StatusCreated))
	if extra.ID == created.ID {
		t.Fatal("invoice create was guarded by the invoice lease")
	}

	a.request(http.MethodPost, "/api/lineledger/edit-locks/release", a.token, "", fmt.Sprintf(`{"token":%q}`, token), 204)
	released := leaseVersion(t, a, row.Id)
	a.request(http.MethodPatch, path, writer.Plaintext, "", `{"contact_id":0}`, http.StatusUnprocessableEntity)
	if got := leaseVersion(t, a, row.Id); got != released {
		t.Fatalf("rolled-back invoice validation moved version %q -> %q", released, got)
	}
	updated := readData[invoiceResource](t, a.request(http.MethodPatch, path, writer.Plaintext, "", renamed, http.StatusOK))
	if updated.CustomerPO == nil || *updated.CustomerPO != "PO-LOCK" || updated.TotalCents != 20000 {
		t.Fatalf("invoice update after release = %+v", updated)
	}
	if got := leaseVersion(t, a, row.Id); got == released {
		t.Fatal("successful invoice update left the conflict version unchanged")
	}

	postedVersion := leaseVersion(t, a, row.Id)
	posted := readData[invoiceResource](t, a.request(http.MethodPost, path+"/post", writer.Plaintext, "", "", http.StatusOK))
	if posted.Status != "posted" || posted.JournalEntryID == nil {
		t.Fatalf("post after release = %+v", posted)
	}
	if got := leaseVersion(t, a, row.Id); got == postedVersion {
		t.Fatal("successful invoice post left the conflict version unchanged")
	}

	voidedVersion := leaseVersion(t, a, row.Id)
	voided := readData[invoiceResource](t, a.request(http.MethodDelete, path, writer.Plaintext, "", "", http.StatusOK))
	if voided.Status != "void" {
		t.Fatalf("void after release = %+v", voided)
	}
	if got := leaseVersion(t, a, row.Id); got == voidedVersion {
		t.Fatal("successful invoice void left the conflict version unchanged")
	}

	draft := readData[invoiceResource](t, a.request(http.MethodPost, "/api/v1/invoices", writer.Plaintext, "",
		invoiceBody("INV-LOCK-DRAFT", customer.GetInt("public_id"), false), http.StatusCreated))
	draftRow := bankingRecord(t, a, ledger.CollectionInvoices, draft.ID)
	draftToken := leaseStaffRecord(t, a, editlock.ResourceInvoices, draftRow.Id, "invoice")
	a.request(http.MethodPost, "/api/lineledger/edit-locks/release", a.token, "", fmt.Sprintf(`{"token":%q}`, draftToken), 204)
	draftVersion := leaseVersion(t, a, draftRow.Id)
	a.request(http.MethodDelete, "/api/v1/invoices/"+itoa(draft.ID), writer.Plaintext, "", "", http.StatusNoContent)
	a.request(http.MethodGet, "/api/v1/invoices/"+itoa(draft.ID), writer.Plaintext, "", "", http.StatusNotFound)
	if got := leaseVersion(t, a, draftRow.Id); got == draftVersion {
		t.Fatal("successful draft delete left the conflict version unchanged")
	}
}

// TestInvoiceLeaseUsesCustomersSection verifies the staff acquire route uses
// the customers section, matching the invoices.* routes.
func TestInvoiceLeaseUsesCustomersSection(t *testing.T) {
	a := newAPITest(t)
	writer := a.issue(a.path, a.token, `["invoices:write"]`)
	customer := setupInvoiceBooks(t, a)
	created := readData[invoiceResource](t, a.request(http.MethodPost, "/api/v1/invoices", writer.Plaintext, "",
		invoiceBody("INV-SECTION", customer.GetInt("public_id"), false), http.StatusCreated))
	row := bankingRecord(t, a, ledger.CollectionInvoices, created.ID)

	if scope, ok := editlock.RequiredWriteScope(editlock.ResourceInvoices); !ok || scope != "invoices:write" {
		t.Fatalf("invoice scope = %q ok=%v", scope, ok)
	}
	if noun := editlock.Noun(editlock.ResourceInvoices); noun != "invoice" {
		t.Fatalf("invoice noun = %q", noun)
	}
	if section, ok := editlock.RequiredStaffSection(editlock.ResourceInvoices); !ok || section != auth.SectionCustomers {
		t.Fatalf("invoice staff section = %q ok=%v", section, ok)
	}
	if !editlock.Supports(editlock.ResourceInvoices) {
		t.Fatal("invoices are missing from Supports")
	}

	setSections := func(userID string, sections ...auth.Section) {
		t.Helper()
		membership, err := a.app.FindFirstRecordByFilter(auth.CollectionCompanyMembers,
			"company = {:company} && user = {:user}",
			dbx.Params{"company": a.company.Id, "user": userID})
		if err != nil {
			t.Fatal(err)
		}
		values := make([]string, 0, len(sections))
		for _, section := range sections {
			values = append(values, string(section))
		}
		membership.Set("sections", values)
		if err := a.app.Save(membership); err != nil {
			t.Fatal(err)
		}
	}

	accountingUser, accountingToken := a.createMember(a.company.Id, "invoice-accounting", auth.RoleCustom, access.New())
	setSections(accountingUser.Id, auth.SectionAccounting)
	a.request(http.MethodPost, "/api/lineledger/companies/first/edit-locks", accountingToken, "",
		fmt.Sprintf(`{"resource":%q,"record_id":%q}`, editlock.ResourceInvoices, row.Id), http.StatusForbidden)

	customersUser, customersToken := a.createMember(a.company.Id, "invoice-customers", auth.RoleCustom, access.New())
	setSections(customersUser.Id, auth.SectionCustomers)
	res := a.request(http.MethodPost, "/api/lineledger/companies/first/edit-locks", customersToken, "",
		fmt.Sprintf(`{"resource":%q,"record_id":%q}`, editlock.ResourceInvoices, row.Id), http.StatusOK)
	var lease struct {
		Acquired bool   `json:"acquired"`
		Token    string `json:"token"`
		Noun     string `json:"noun"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &lease); err != nil {
		t.Fatal(err)
	}
	if !lease.Acquired || lease.Token == "" || lease.Noun != "invoice" {
		t.Fatalf("customers invoice lease = %s", res.Body.String())
	}
}

// TestInvoiceEditLockMigrationKeepsEarlierLeases proves migration 0201 appends
// invoices after the earlier select values, keeps every earlier lease row, and
// reverses only the invoice value and its lease rows.
func TestInvoiceEditLockMigrationKeepsEarlierLeases(t *testing.T) {
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ClearBootstrap() })
	app.Settings().Logs.MaxDays = 0

	const phaseFile = "1795700201_phase4_invoice_edit_locks.go"
	var before, upgrade core.MigrationsList
	for _, item := range core.AppMigrations.Items() {
		if item.File == phaseFile {
			upgrade.Add(item)
			break
		}
		before.Add(item)
		upgrade.Add(item)
	}
	if len(upgrade.Items()) != len(before.Items())+1 {
		t.Fatal("invoice edit-lock migration was not registered")
	}
	if _, err := core.NewMigrationsRunner(app, before).Up(); err != nil {
		t.Fatal(err)
	}
	if err := app.ReloadCachedCollections(); err != nil {
		t.Fatal(err)
	}

	company := core.NewRecord(mustCollection(t, app, "companies"))
	company.Set("name", "invoice locks")
	company.Set("slug", "invoice-locks")
	company.Set("active", true)
	company.Set("currency_code", "CAD")
	company.Set("timezone", "UTC")
	company.Set("fiscal_year_start_month", 1)
	if err := app.Save(company); err != nil {
		t.Fatal(err)
	}

	prior := append([]string(nil), mustCollection(t, app, "edit_locks").Fields.GetByName("resource").(*core.SelectField).Values...)
	priorTail := []string{editlock.ResourceExpenses, editlock.ResourceJournalTemplates, editlock.ResourceTaxReturns, editlock.ResourceSalesReceipts}
	if len(prior) < len(priorTail) || !equalStringList(prior[len(prior)-len(priorTail):], priorTail) {
		t.Fatalf("select before invoice locks = %v, want ending %v", prior, priorTail)
	}
	if strings.Contains(","+strings.Join(prior, ",")+",", ",invoices,") {
		t.Fatalf("select before invoice locks already contains invoices: %v", prior)
	}

	leases := map[string]string{}
	for i, resource := range prior {
		token := fmt.Sprintf("%040d", i+1)
		leases[saveEditLease(t, app, company.Id, resource, resource+"-row", token).Id] = token
	}

	if _, err := core.NewMigrationsRunner(app, upgrade).Up(); err != nil {
		t.Fatal(err)
	}
	if err := app.ReloadCachedCollections(); err != nil {
		t.Fatal(err)
	}
	expanded := append(append([]string(nil), prior...), editlock.ResourceInvoices)
	assertEditLockResources(t, app, expanded)
	if supported := editlock.SupportedResources(); len(supported) < len(expanded) ||
		!equalStringList(expanded, supported[:len(expanded)]) {
		t.Fatalf("expanded select = %v, supported = %v", expanded, editlock.SupportedResources())
	}
	for id, token := range leases {
		if got := leaseToken(t, app, id); got != token {
			t.Fatalf("earlier lease token after up = %q, want %q", got, token)
		}
	}

	invoiceLease := saveEditLease(t, app, company.Id, editlock.ResourceInvoices, "invoice-row", strings.Repeat("i", 40))
	if _, err := core.NewMigrationsRunner(app, upgrade).Down(1); err != nil {
		t.Fatal(err)
	}
	if err := app.ReloadCachedCollections(); err != nil {
		t.Fatal(err)
	}
	assertEditLockResources(t, app, prior)
	for id, token := range leases {
		if got := leaseToken(t, app, id); got != token {
			t.Fatalf("earlier lease token after down = %q, want %q", got, token)
		}
	}
	if _, err := app.FindRecordById("edit_locks", invoiceLease.Id); err == nil {
		t.Fatal("down migration left an invoice lease in the narrowed select")
	}
	rows, err := app.FindRecordsByFilter("edit_locks", "company = {:company}", "", 0, 0, dbx.Params{"company": company.Id})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(prior) {
		t.Fatalf("edit locks after down = %d, want the %d earlier leases", len(rows), len(prior))
	}

	if _, err := core.NewMigrationsRunner(app, upgrade).Up(); err != nil {
		t.Fatal(err)
	}
	if err := app.ReloadCachedCollections(); err != nil {
		t.Fatal(err)
	}
	assertEditLockResources(t, app, expanded)
	if _, err := app.FindRecordById("edit_locks", invoiceLease.Id); err == nil {
		t.Fatal("re-applying the migration restored a deleted invoice lease")
	}
}

func setupInvoiceBooks(t *testing.T, a *apiTest) *core.Record {
	t.Helper()
	ar := a.bankRecAccount(a.company.Id, 1100, "1100", "Accounts Receivable", "asset", "accounts_receivable", "debit", "")
	ar.Set("is_system", true)
	if err := a.app.Save(ar); err != nil {
		t.Fatal(err)
	}
	a.bankRecAccount(a.company.Id, 4000, "4000", "Sales", "income", "income", "credit", "")
	return a.save(ledger.CollectionContacts, map[string]any{
		"public_id": 501, "company": a.company.Id, "display_name": "North Customer",
		"is_customer": true, "is_active": true,
	})
}
