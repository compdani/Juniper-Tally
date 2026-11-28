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
)

// TestAssetMachineWritesRespectStaffLease covers the v1 AssetController
// update/delete parity: a live staff lease refuses both methods with 423 and
// Retry-After, an unrelated tenant still gets 404, create is not guarded, and
// the lease version only moves for a write that commits.
func TestAssetMachineWritesRespectStaffLease(t *testing.T) {
	a := newAPITest(t)
	other := a.createCompany("second")
	_, otherToken := a.createMember(other.Id, "second-owner", auth.RoleOwner, access.New())
	writer := a.issue(a.path, a.token, `["assets:write"]`)
	foreign := a.issue("/api/lineledger/companies/second/api-keys", otherToken, `["assets:write"]`)
	assetAcct, _, _ := a.setupAssetAccounts()

	createBody := fmt.Sprintf(`{"name":"Delivery van","asset_account_id":%d,"acquired_date":"2026-01-15","cost_cents":4500000}`,
		assetAcct.GetInt64("public_id"))
	created := readData[assetResource](t, a.request(http.MethodPost, assetsURL, writer.Plaintext, "", createBody, http.StatusCreated))
	row := a.assetByPublicID(created.ID)
	path := fmt.Sprintf("%s/%d", assetsURL, created.ID)
	token := leaseStaffRecord(t, a, editlock.ResourceAssets, row.Id, "asset")
	version := leaseVersion(t, a, row.Id)
	const message = "This asset is being edited by someone else in LineLedger. Try again shortly."
	renamed := fmt.Sprintf(`{"name":"Cargo van","asset_account_id":%d,"acquired_date":"2026-01-20","cost_cents":5000000}`,
		assetAcct.GetInt64("public_id"))

	a.request(http.MethodGet, path, writer.Plaintext, "", "", http.StatusOK)
	for _, method := range []string{http.MethodPut, http.MethodPatch} {
		assertMachineLocked(t, a, method, path, writer.Plaintext, renamed, message, token)
		a.request(method, path, foreign.Plaintext, "", renamed, http.StatusNotFound)
	}
	assertMachineLocked(t, a, http.MethodDelete, path, writer.Plaintext, "", message, token)
	a.request(http.MethodDelete, path, foreign.Plaintext, "", "", http.StatusNotFound)

	// A held lease refuses before body validation, matching the Laravel
	// middleware that runs ahead of controller validation.
	assertMachineLocked(t, a, http.MethodPatch, path, writer.Plaintext, `{"name":""}`, message, token)
	if got := leaseVersion(t, a, row.Id); got != version {
		t.Fatalf("refused asset write moved version %q -> %q", version, got)
	}
	current := readData[assetResource](t, a.request(http.MethodGet, path, writer.Plaintext, "", "", http.StatusOK))
	if current.Name != "Delivery van" || current.CostCents != 4500000 {
		t.Fatalf("refused asset changed: %+v", current)
	}

	beforeMissing := editLockCount(t, a)
	a.request(http.MethodPatch, assetsURL+"/999999", writer.Plaintext, "", renamed, http.StatusNotFound)
	a.request(http.MethodDelete, assetsURL+"/not-a-number", writer.Plaintext, "", "", http.StatusNotFound)
	if editLockCount(t, a) != beforeMissing {
		t.Fatal("missing asset lookup created or removed a lease")
	}

	extra := readData[assetResource](t, a.request(http.MethodPost, assetsURL, writer.Plaintext, "",
		fmt.Sprintf(`{"name":"Second van","asset_account_id":%d,"acquired_date":"2026-01-16","cost_cents":100}`,
			assetAcct.GetInt64("public_id")), http.StatusCreated))
	if extra.ID == created.ID {
		t.Fatal("asset create was guarded by the fixed-asset lease")
	}

	a.request(http.MethodPost, "/api/lineledger/edit-locks/release", a.token, "", fmt.Sprintf(`{"token":%q}`, token), 204)
	released := leaseVersion(t, a, row.Id)
	a.request(http.MethodPatch, path, writer.Plaintext, "", `{"name":""}`, http.StatusUnprocessableEntity)
	if got := leaseVersion(t, a, row.Id); got != released {
		t.Fatalf("rolled-back asset validation moved version %q -> %q", released, got)
	}
	updated := readData[assetResource](t, a.request(http.MethodPatch, path, writer.Plaintext, "", renamed, http.StatusOK))
	if updated.Name != "Cargo van" || updated.CostCents != 5000000 {
		t.Fatalf("asset update after release = %+v", updated)
	}
	if got := leaseVersion(t, a, row.Id); got == released {
		t.Fatal("successful asset update left the conflict version unchanged")
	}
	deletedVersion := leaseVersion(t, a, row.Id)
	a.request(http.MethodDelete, path, writer.Plaintext, "", "", http.StatusNoContent)
	a.request(http.MethodGet, path, writer.Plaintext, "", "", http.StatusNotFound)
	if got := leaseVersion(t, a, row.Id); got == deletedVersion {
		t.Fatal("successful asset delete left the conflict version unchanged")
	}
}

// TestAssetLeaseUsesAccountingSection verifies the staff acquire route uses
// the same accounting section as the web assets.* routes, and that the asset
// registry entries match Laravel's Asset edit-lock row.
func TestAssetLeaseUsesAccountingSection(t *testing.T) {
	a := newAPITest(t)
	writer := a.issue(a.path, a.token, `["assets:write"]`)
	assetAcct, _, _ := a.setupAssetAccounts()
	created := readData[assetResource](t, a.request(http.MethodPost, assetsURL, writer.Plaintext, "",
		fmt.Sprintf(`{"name":"Section test","asset_account_id":%d,"acquired_date":"2026-01-15","cost_cents":1}`,
			assetAcct.GetInt64("public_id")), http.StatusCreated))
	row := a.assetByPublicID(created.ID)

	if scope, ok := editlock.RequiredWriteScope(editlock.ResourceAssets); !ok || scope != "assets:write" {
		t.Fatalf("asset scope = %q ok=%v", scope, ok)
	}
	if noun := editlock.Noun(editlock.ResourceAssets); noun != "asset" {
		t.Fatalf("asset noun = %q", noun)
	}
	if section, ok := editlock.RequiredStaffSection(editlock.ResourceAssets); !ok || section != auth.SectionAccounting {
		t.Fatalf("asset staff section = %q ok=%v", section, ok)
	}
	if !editlock.Supports(editlock.ResourceAssets) {
		t.Fatal("assets are missing from Supports")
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

	listsUser, listsToken := a.createMember(a.company.Id, "lists-only", auth.RoleCustom, access.New())
	setSections(listsUser.Id, auth.SectionLists)
	a.request(http.MethodPost, "/api/lineledger/companies/first/edit-locks", listsToken, "",
		fmt.Sprintf(`{"resource":%q,"record_id":%q}`, editlock.ResourceAssets, row.Id), http.StatusForbidden)

	accountingUser, accountingToken := a.createMember(a.company.Id, "asset-accounting", auth.RoleCustom, access.New())
	setSections(accountingUser.Id, auth.SectionAccounting)
	res := a.request(http.MethodPost, "/api/lineledger/companies/first/edit-locks", accountingToken, "",
		fmt.Sprintf(`{"resource":%q,"record_id":%q}`, editlock.ResourceAssets, row.Id), http.StatusOK)
	var lease struct {
		Acquired bool   `json:"acquired"`
		Token    string `json:"token"`
		Noun     string `json:"noun"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &lease); err != nil {
		t.Fatal(err)
	}
	if !lease.Acquired || lease.Token == "" || lease.Noun != "asset" {
		t.Fatalf("accounting asset lease = %s", res.Body.String())
	}
}

// TestAssetEditLockMigrationKeepsEarlierLeases proves migration 0033 appends
// assets after the banking/item values, keeps every earlier lease row, and
// reverses only the asset value and its lease rows.
func TestAssetEditLockMigrationKeepsEarlierLeases(t *testing.T) {
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ClearBootstrap() })
	app.Settings().Logs.MaxDays = 0

	const phaseFile = "1795700033_phase4_asset_edit_locks.go"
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
		t.Fatal("fixed-asset edit-lock migration was not registered")
	}
	if _, err := core.NewMigrationsRunner(app, before).Up(); err != nil {
		t.Fatal(err)
	}
	if err := app.ReloadCachedCollections(); err != nil {
		t.Fatal(err)
	}

	company := core.NewRecord(mustCollection(t, app, "companies"))
	company.Set("name", "asset locks")
	company.Set("slug", "asset-locks")
	company.Set("active", true)
	company.Set("currency_code", "CAD")
	company.Set("timezone", "UTC")
	company.Set("fiscal_year_start_month", 1)
	if err := app.Save(company); err != nil {
		t.Fatal(err)
	}

	prior := append([]string(nil), mustCollection(t, app, "edit_locks").Fields.GetByName("resource").(*core.SelectField).Values...)
	for _, name := range []string{"accounts", "journal_entries", "asset_categories", "payment_terms", "payment_methods", "tax_agencies", "tax_codes", "contacts", "deposits", "cheques", "items"} {
		if !strings.Contains(","+strings.Join(prior, ",")+",", ","+name+",") {
			t.Fatalf("select before asset locks = %v, missing %s", prior, name)
		}
	}
	if strings.Contains(","+strings.Join(prior, ",")+",", ",assets,") {
		t.Fatalf("select before asset locks already contains assets: %v", prior)
	}

	leases := map[string]string{}
	for i, resource := range prior {
		token := strings.Repeat(string(rune('a'+i)), 40)
		leases[saveEditLease(t, app, company.Id, resource, resource+"-row", token).Id] = token
	}

	if _, err := core.NewMigrationsRunner(app, upgrade).Up(); err != nil {
		t.Fatal(err)
	}
	if err := app.ReloadCachedCollections(); err != nil {
		t.Fatal(err)
	}
	expanded := append(append([]string(nil), prior...), editlock.ResourceAssets)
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

	assetLease := saveEditLease(t, app, company.Id, editlock.ResourceAssets, "asset-row", strings.Repeat("z", 40))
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
	if _, err := app.FindRecordById("edit_locks", assetLease.Id); err == nil {
		t.Fatal("down migration left an asset lease in the narrowed select")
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
	for id, token := range leases {
		if got := leaseToken(t, app, id); got != token {
			t.Fatalf("earlier lease token after re-up = %q, want %q", got, token)
		}
	}
	if _, err := app.FindRecordById("edit_locks", assetLease.Id); err == nil {
		t.Fatal("re-applying the migration restored a deleted asset lease")
	}
}
