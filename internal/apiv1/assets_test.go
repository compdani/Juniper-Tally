package apiv1

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
)

const assetsURL = "/api/v1/assets"

func (a *apiTest) assetAccount(companyID string, publicID int64, code, name, accountType, subtype, normalBalance string) *core.Record {
	a.t.Helper()
	return a.save("accounts", map[string]any{
		"company": companyID, "public_id": publicID, "code": code, "name": name,
		"type": accountType, "subtype": subtype, "normal_balance": normalBalance, "is_active": true,
	})
}

func (a *apiTest) setupAssetAccounts() (asset, accum, expense *core.Record) {
	a.t.Helper()
	return a.assetAccount(a.company.Id, 1001, "1800", "Equipment", "asset", "fixed_asset", "debit"),
		a.assetAccount(a.company.Id, 1002, "1810", "Accumulated Depreciation", "asset", "fixed_asset", "credit"),
		a.assetAccount(a.company.Id, 5001, "5300", "Depreciation Expense", "expense", "expense", "debit")
}

func (a *apiTest) assetByPublicID(publicID int64) *core.Record {
	a.t.Helper()
	rec, err := a.app.FindFirstRecordByFilter(ledger.CollectionAssets,
		"company = {:company} && public_id = {:id}",
		dbx.Params{"company": a.company.Id, "id": publicID})
	if err != nil {
		a.t.Fatal(err)
	}
	return rec
}

func TestAssetsCRUDMatchesV1Shape(t *testing.T) {
	a := newAPITest(t)
	writer := a.issue(a.path, a.token, `["assets:write"]`)
	reader := a.issue(a.path, a.token, `["accounting:read"]`)
	assetAcct, accumAcct, expenseAcct := a.setupAssetAccounts()
	category := a.save("asset_categories", map[string]any{
		"public_id": 501, "company": a.company.Id, "name": "Vehicles", "is_active": true,
	})

	body := fmt.Sprintf(`{"name":" Delivery van ","description":null,"asset_category_id":%d,
		"asset_account_id":%d,"accumulated_depreciation_account_id":"%d","depreciation_expense_account_id":%d,
		"serial_number":" SN-1 ","location":" Yard ","acquired_date":"2026-01-15","in_service_date":null,
		"cost_cents":"4500000","salvage_value_cents":null,"useful_life_months":"60","notes":" fleet ","is_active":true}`,
		category.GetInt64("public_id"), assetAcct.GetInt64("public_id"), accumAcct.GetInt64("public_id"), expenseAcct.GetInt64("public_id"))
	res := a.request(http.MethodPost, assetsURL, writer.Plaintext, "", body, 201)
	asset := readData[assetResource](t, res)

	if asset.ID <= 0 || asset.Name != "Delivery van" || !strings.HasPrefix(asset.AssetNo, "AST-") {
		t.Fatalf("unexpected create: %+v", asset)
	}
	if asset.Description != nil || asset.SerialNumber == nil || *asset.SerialNumber != "SN-1" ||
		asset.Location == nil || *asset.Location != "Yard" || asset.Notes == nil || *asset.Notes != "fleet" {
		t.Fatalf("text fields were not trimmed/stored: %+v", asset)
	}
	if asset.AssetCategoryID == nil || *asset.AssetCategoryID != 501 ||
		asset.AssetAccountID == nil || *asset.AssetAccountID != 1001 ||
		asset.AccumulatedDepreciationAccountID == nil || *asset.AccumulatedDepreciationAccountID != 1002 ||
		asset.DepreciationExpenseAccountID == nil || *asset.DepreciationExpenseAccountID != 5001 {
		t.Fatalf("relations were not resolved: %+v", asset)
	}
	if asset.AcquiredDate == nil || *asset.AcquiredDate != "2026-01-15" ||
		asset.InServiceDate != nil || asset.CostCents != 4500000 || asset.SalvageValueCents != 0 ||
		asset.UsefulLifeMonths == nil || *asset.UsefulLifeMonths != 60 ||
		asset.Status == nil || *asset.Status != "in-service" || !asset.IsActive {
		t.Fatalf("unexpected money/date/status fields: %+v", asset)
	}
	if asset.DisposedAt != nil || asset.DisposalNotes != nil || asset.SourceType != nil || asset.SourceID != nil {
		t.Fatalf("unexpected optional fields: %+v", asset)
	}
	if asset.CreatedAt == nil {
		t.Fatal("created_at is missing")
	}
	if _, err := time.Parse(time.RFC3339, *asset.CreatedAt); err != nil {
		t.Fatalf("created_at is not ISO-8601: %v", err)
	}

	var raw map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	data := raw["data"].(map[string]any)
	for _, key := range []string{
		"id", "asset_no", "name", "description", "asset_category_id", "asset_account_id",
		"accumulated_depreciation_account_id", "depreciation_expense_account_id", "serial_number",
		"location", "acquired_date", "in_service_date", "cost_cents", "salvage_value_cents",
		"useful_life_months", "status", "disposed_at", "disposal_notes", "notes", "is_active",
		"source_type", "source_id", "created_at",
	} {
		if _, ok := data[key]; !ok {
			t.Fatalf("legacy response key %q is missing", key)
		}
	}

	if stored := a.assetByPublicID(asset.ID); stored.GetString("status") != "active" {
		t.Fatalf("native staff workflow status = %q, want active", stored.GetString("status"))
	}
	assetPath := fmt.Sprintf("%s/%d", assetsURL, asset.ID)
	shown := readData[assetResource](t, a.request(http.MethodGet, assetPath, reader.Plaintext, "", "", 200))
	if shown.ID != asset.ID || shown.AssetNo != asset.AssetNo {
		t.Fatalf("unexpected show: %+v", shown)
	}

	stored := a.assetByPublicID(asset.ID)
	stored.Set("status", "fully_depreciated")
	stored.Set("source_type", "bill")
	stored.Set("source_id", 117)
	if err := a.app.Save(stored); err != nil {
		t.Fatal(err)
	}
	fullyDepreciated := readData[assetResource](t, a.request(http.MethodGet, assetPath, reader.Plaintext, "", "", 200))
	if fullyDepreciated.SourceType == nil || *fullyDepreciated.SourceType != `App\Models\Bill` ||
		fullyDepreciated.SourceID == nil || *fullyDepreciated.SourceID != 117 {
		t.Fatalf("asset source projection = %+v", fullyDepreciated)
	}
	if fullyDepreciated.Status == nil || *fullyDepreciated.Status != "in-service" {
		t.Fatalf("fully depreciated asset projection = %+v", fullyDepreciated)
	}

	updated := readData[assetResource](t, a.request(http.MethodPatch, assetPath, writer.Plaintext, "",
		fmt.Sprintf(`{"name":"Cargo van","asset_category_id":null,"asset_account_id":%d,
			"accumulated_depreciation_account_id":null,"depreciation_expense_account_id":null,
			"serial_number":null,"location":null,"acquired_date":"2026-01-20","in_service_date":"2026-02-01",
			"cost_cents":5000000,"salvage_value_cents":100000,"useful_life_months":null,
			"status":"sold","disposed_at":"2026-03-01","disposal_notes":" Sold to neighbor ","notes":null,
			"is_active":false,"asset_no":"IGNORED"}`, assetAcct.GetInt64("public_id")), 200))
	if updated.Name != "Cargo van" || updated.AssetNo != asset.AssetNo || updated.AssetCategoryID != nil ||
		updated.AccumulatedDepreciationAccountID != nil || updated.DepreciationExpenseAccountID != nil ||
		updated.SerialNumber != nil || updated.Location != nil || updated.InServiceDate == nil ||
		*updated.InServiceDate != "2026-02-01" || updated.CostCents != 5000000 || updated.SalvageValueCents != 100000 ||
		updated.UsefulLifeMonths != nil || updated.Status == nil || *updated.Status != "sold" ||
		updated.DisposedAt == nil || *updated.DisposedAt != "2026-03-01" ||
		updated.DisposalNotes == nil || *updated.DisposalNotes != "Sold to neighbor" || updated.Notes != nil || updated.IsActive {
		t.Fatalf("unexpected update: %+v", updated)
	}

	// Omitting optional fields clears them, matching SaveAsset. Omitting status
	// preserves a retired status and its disposal fields (safety deviation).
	preserved := readData[assetResource](t, a.request(http.MethodPatch, assetPath, writer.Plaintext, "",
		fmt.Sprintf(`{"name":"Cargo van","asset_account_id":%d,"acquired_date":"2026-01-20","cost_cents":5000000}`,
			assetAcct.GetInt64("public_id")), 200))
	if preserved.Status == nil || *preserved.Status != "sold" || preserved.DisposedAt == nil ||
		*preserved.DisposedAt != "2026-03-01" || preserved.DisposalNotes == nil ||
		*preserved.DisposalNotes != "Sold to neighbor" || preserved.IsActive ||
		preserved.InServiceDate == nil || *preserved.InServiceDate != "2026-02-01" || preserved.AssetCategoryID != nil {
		t.Fatalf("omitted fields were not cleared or retired state was not preserved: %+v", preserved)
	}

	// Moving a retired record back to in-service is allowed only when the caller
	// explicitly asks for it (the disposal journal, if any, is not reversed).
	restored := readData[assetResource](t, a.request(http.MethodPatch, assetPath, writer.Plaintext, "",
		fmt.Sprintf(`{"name":"Cargo van","asset_account_id":%d,"acquired_date":"2026-01-20","cost_cents":5000000,"status":"in-service","disposed_at":null}`,
			assetAcct.GetInt64("public_id")), 200))
	if restored.Status == nil || *restored.Status != "in-service" || restored.DisposedAt != nil {
		t.Fatalf("explicit in-service restore failed: %+v", restored)
	}

	a.request(http.MethodPatch, assetPath, writer.Plaintext, "",
		fmt.Sprintf(`{"name":"Cargo van","asset_account_id":%d,"acquired_date":"2026-01-20","cost_cents":5000000,"status":"disposed"}`, assetAcct.GetInt64("public_id")), 422)

	a.request(http.MethodDelete, assetPath, writer.Plaintext, "", "", 204)
	a.request(http.MethodGet, assetPath, reader.Plaintext, "", "", 404)
	var deletedAt string
	if err := a.app.DB().NewQuery("SELECT deleted_at FROM " + ledger.CollectionAssets + " WHERE company = {:company} AND public_id = {:id}").
		Bind(dbx.Params{"company": a.company.Id, "id": asset.ID}).Row(&deletedAt); err != nil {
		t.Fatal(err)
	}
	if deletedAt == "" {
		t.Fatal("delete removed the row or left deleted_at empty")
	}
	recreated := readData[assetResource](t, a.request(http.MethodPost, assetsURL, writer.Plaintext, "",
		fmt.Sprintf(`{"name":"Replacement","asset_account_id":%d,"acquired_date":"2026-04-01","cost_cents":1}`, assetAcct.GetInt64("public_id")), 201))
	if recreated.ID == asset.ID {
		t.Fatal("soft delete reused the public-id sequence")
	}

	assertAudit(t, a.app, a.company.Id, auditActionAssetCreated, writer.ID, string(access.ActorAPIKey), writer.Plaintext, digest(writer.Plaintext))
	assertAudit(t, a.app, a.company.Id, auditActionAssetUpdated, writer.ID, string(access.ActorAPIKey), writer.Plaintext, digest(writer.Plaintext))
	assertAudit(t, a.app, a.company.Id, auditActionAssetDeleted, writer.ID, string(access.ActorAPIKey), writer.Plaintext, digest(writer.Plaintext))
}

func TestAssetsValidationTenantAndScopes(t *testing.T) {
	a := newAPITest(t)
	writer := a.issue(a.path, a.token, `["assets:write"]`)
	reader := a.issue(a.path, a.token, `["assets:read"]`)
	assetAcct, _, _ := a.setupAssetAccounts()
	bank := a.assetAccount(a.company.Id, 1003, "1000", "Chequing", "asset", "bank", "debit")
	category := a.save("asset_categories", map[string]any{
		"public_id": 601, "company": a.company.Id, "name": "Tools", "is_active": true,
	})

	other := a.createCompany("second")
	_, otherToken := a.createMember(other.Id, "second-owner", auth.RoleOwner, access.New())
	foreign := a.issue("/api/lineledger/companies/second/api-keys", otherToken, `["assets:write"]`)
	foreignAccount := a.assetAccount(other.Id, 9001, "1800", "Foreign Equipment", "asset", "fixed_asset", "debit")
	foreignCategory := a.save("asset_categories", map[string]any{
		"public_id": 901, "company": other.Id, "name": "Foreign", "is_active": true,
	})

	base := fmt.Sprintf(`{"name":"Pickup","asset_account_id":%d,"acquired_date":"2026-01-15","cost_cents":1000`, assetAcct.GetInt64("public_id"))
	a.request(http.MethodPost, assetsURL, writer.Plaintext, "", `{"name":"Pickup","acquired_date":"2026-01-15","cost_cents":1000}`, 422)
	a.request(http.MethodPost, assetsURL, writer.Plaintext, "",
		fmt.Sprintf(`{"name":"Pickup","asset_account_id":%d,"acquired_date":"2026-01-15","cost_cents":1000}`, bank.GetInt64("public_id")), 422)
	a.request(http.MethodPost, assetsURL, writer.Plaintext, "",
		fmt.Sprintf(`{"name":"Pickup","asset_account_id":%d,"acquired_date":"2026-01-15","cost_cents":1000}`, foreignAccount.GetInt64("public_id")), 422)
	a.request(http.MethodPost, assetsURL, writer.Plaintext, "", base+fmt.Sprintf(`,"asset_category_id":%d}`, foreignCategory.GetInt64("public_id")), 422)
	a.request(http.MethodPost, assetsURL, writer.Plaintext, "", base+`,"status":"disposed"}`, 422)
	a.request(http.MethodPost, assetsURL, writer.Plaintext, "", base+`,"status":"nonsense","disposed_at":"2026-01-15"}`, 422)
	a.request(http.MethodPost, assetsURL, writer.Plaintext, "", base+`,"acquired_date":"not-a-date"}`, 422)
	a.request(http.MethodPost, assetsURL, writer.Plaintext, "", base+`,"cost_cents":-1}`, 422)
	a.request(http.MethodPost, assetsURL, writer.Plaintext, "", base+`,"cost_cents":1000000000000}`, 422)
	a.request(http.MethodPost, assetsURL, writer.Plaintext, "", base+`,"useful_life_months":0}`, 422)
	a.request(http.MethodPost, assetsURL, writer.Plaintext, "", base+`,"useful_life_months":1201}`, 422)
	a.request(http.MethodPost, assetsURL, writer.Plaintext, "", base+`,"is_active":null}`, 422)
	a.request(http.MethodPost, assetsURL, writer.Plaintext, "", base+`,"asset_no":"`+strings.Repeat("A", 41)+`"}`, 422)

	custom := readData[assetResource](t, a.request(http.MethodPost, assetsURL, writer.Plaintext, "", base+`,"asset_no":"AST-CUSTOM"}`, 201))
	customPath := fmt.Sprintf("%s/%d", assetsURL, custom.ID)
	a.request(http.MethodPost, assetsURL, writer.Plaintext, "", base+`,"asset_no":"AST-CUSTOM"}`, 422)
	a.request(http.MethodDelete, customPath, writer.Plaintext, "", "", 204)
	a.request(http.MethodPost, assetsURL, writer.Plaintext, "", base+`,"asset_no":"AST-CUSTOM"}`, 422)

	a.request(http.MethodPatch, customPath, writer.Plaintext, "", `{"name":"Only"}`, 404)
	otherAsset := readData[assetResource](t, a.request(http.MethodPost, assetsURL, foreign.Plaintext, "",
		fmt.Sprintf(`{"name":"Foreign pickup","asset_account_id":%d,"acquired_date":"2026-01-15","cost_cents":1000}`, foreignAccount.GetInt64("public_id")), 201))
	a.request(http.MethodGet, fmt.Sprintf("%s/%d", assetsURL, otherAsset.ID), reader.Plaintext, "", "", 404)
	a.request(http.MethodPatch, fmt.Sprintf("%s/%d", assetsURL, otherAsset.ID), writer.Plaintext, "",
		fmt.Sprintf(`{"name":"Cross tenant","asset_account_id":%d,"acquired_date":"2026-01-15","cost_cents":1000}`, assetAcct.GetInt64("public_id")), 404)
	a.request(http.MethodDelete, fmt.Sprintf("%s/%d", assetsURL, otherAsset.ID), writer.Plaintext, "", "", 404)

	a.request(http.MethodPost, assetsURL, reader.Plaintext, "",
		fmt.Sprintf(`{"name":"Read only","asset_account_id":%d,"acquired_date":"2026-01-15","cost_cents":1}`, assetAcct.GetInt64("public_id")), 403)
	a.request(http.MethodGet, assetsURL, "", "", "", 401)
	a.request(http.MethodPost, assetsURL, writer.Plaintext, "", `{"name":"With tools","asset_account_id":+"x"}`, 422)
	a.request(http.MethodPost, assetsURL, writer.Plaintext, "",
		fmt.Sprintf(`{"name":"With category","asset_account_id":%d,"acquired_date":"2026-01-15","cost_cents":1000,"asset_category_id":%d}`,
			assetAcct.GetInt64("public_id"), category.GetInt64("public_id")), 201)
}

func TestAssetsListFiltersSortingAndTenantScope(t *testing.T) {
	a := newAPITest(t)
	writer := a.issue(a.path, a.token, `["assets:write"]`)
	reader := a.issue(a.path, a.token, `["assets:read"]`)
	assetAcct, _, _ := a.setupAssetAccounts()

	create := func(name, assetNo, serial, location, acquired, status string, cost int64) assetResource {
		extra := ""
		if status != "" {
			extra += fmt.Sprintf(`,"status":%q`, status)
			if status == "disposed" || status == "sold" || status == "lost" {
				extra += `,"disposed_at":"2026-06-01"`
			}
		}
		return readData[assetResource](t, a.request(http.MethodPost, assetsURL, writer.Plaintext, "",
			fmt.Sprintf(`{"name":%q,"asset_no":%q,"serial_number":%q,"location":%q,"asset_account_id":%d,"acquired_date":%q,"cost_cents":%d%s}`,
				name, assetNo, serial, location, assetAcct.GetInt64("public_id"), acquired, cost, extra), 201))
	}
	zebra := create("Zebra", "AST-Z", "SN-Z", "North", "2026-01-10", "", 300)
	create("Alpha", "AST-A", "SN-A", "South", "2026-02-10", "", 100)
	create("Mango", "AST-M", "SN-M", "Yard", "2026-03-10", "disposed", 200)

	// A native QuickBooks-era row uses the "active" sentinel and must still
	// match legacy in-service filtering and projection.
	native := a.save("assets", map[string]any{
		"company": a.company.Id, "public_id": 7001, "asset_no": "AST-N", "name": "Native",
		"serial_number": "SN-N", "location": "Depot", "asset_account": assetAcct.Id,
		"acquired_date": "2026-04-10", "in_service_date": "2026-04-10",
		"cost_cents": 50, "salvage_value_cents": 0, "useful_life_months": 12,
		"accumulated_depreciation_cents": 0, "status": "active", "is_active": true,
	})

	var list struct {
		Data  []assetResource `json:"data"`
		Links pageLinks       `json:"links"`
		Meta  pageMeta        `json:"meta"`
	}
	res := a.request(http.MethodGet, assetsURL, reader.Plaintext, "", "", 200)
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if list.Meta.Total != 4 || len(list.Data) != 4 {
		t.Fatalf("unexpected list total: %+v", list.Meta)
	}
	if list.Data[0].AssetNo != "AST-N" || list.Data[3].AssetNo != "AST-Z" {
		t.Fatalf("default sort should be id descending: %+v", list.Data)
	}

	res = a.request(http.MethodGet, assetsURL+"?status=in-service", reader.Plaintext, "", "", 200)
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if list.Meta.Total != 3 {
		t.Fatalf("in-service must include the native active sentinel: %+v", list.Meta)
	}
	foundNative := false
	for _, item := range list.Data {
		if item.ID == native.GetInt64("public_id") {
			foundNative = item.Status != nil && *item.Status == "in-service"
		}
	}
	if !foundNative {
		t.Fatal("native active row was not projected as in-service")
	}

	res = a.request(http.MethodGet, assetsURL+"?status=disposed", reader.Plaintext, "", "", 200)
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if list.Meta.Total != 1 || list.Data[0].Name != "Mango" {
		t.Fatalf("disposed filter failed: %+v", list)
	}

	for query, want := range map[string]int{
		"search=Zeb":                    1,
		"search=SN-M":                   1,
		"search=Yard":                   1,
		"search=AST-A":                  1,
		"from=2026-02-01":               3,
		"to=2026-02-28":                 2,
		"from=2026-02-01&to=2026-03-31": 2,
	} {
		res = a.request(http.MethodGet, assetsURL+"?"+query, reader.Plaintext, "", "", 200)
		if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		if list.Meta.Total != int64(want) {
			t.Fatalf("%s total = %d, want %d (%+v)", query, list.Meta.Total, want, list.Data)
		}
	}

	res = a.request(http.MethodGet, assetsURL+"?sort=name&direction=asc&per_page=2", reader.Plaintext, "", "", 200)
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Data) != 2 || list.Data[0].Name != "Alpha" || list.Data[1].Name != "Mango" ||
		list.Meta.LastPage != 2 || list.Links.Next == nil || !strings.Contains(*list.Links.Next, "sort=name") {
		t.Fatalf("unexpected sorted page: %+v", list)
	}

	res = a.request(http.MethodGet, assetsURL+"?sort=cost_cents", reader.Plaintext, "", "", 200)
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if list.Data[0].ID != zebra.ID {
		t.Fatalf("explicit sort without direction must descend: %+v", list.Data)
	}

	// Filtered links keep status/from/to, and a soft-deleted row stays hidden.
	res = a.request(http.MethodGet, assetsURL+"?status=disposed&from=2026-01-01&per_page=1", reader.Plaintext, "", "", 200)
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if list.Meta.Total != 1 || list.Links.First == nil || !strings.Contains(*list.Links.First, "status=disposed") ||
		!strings.Contains(*list.Links.First, "from=2026-01-01") {
		t.Fatalf("filtered pagination links lost filters: %+v", list)
	}
	a.request(http.MethodDelete, fmt.Sprintf("%s/%d", assetsURL, zebra.ID), writer.Plaintext, "", "", 204)
	res = a.request(http.MethodGet, assetsURL, reader.Plaintext, "", "", 200)
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if list.Meta.Total != 3 {
		t.Fatalf("soft-deleted row appeared in the list: %+v", list.Meta)
	}

	other := a.createCompany("second")
	_, otherToken := a.createMember(other.Id, "second-owner", auth.RoleOwner, access.New())
	otherKey := a.issue("/api/lineledger/companies/second/api-keys", otherToken, `["assets:write"]`)
	a.assetAccount(other.Id, 9101, "1800", "Other Equipment", "asset", "fixed_asset", "debit")
	otherAsset := readData[assetResource](t, a.request(http.MethodPost, assetsURL, otherKey.Plaintext, "",
		`{"name":"Other","asset_account_id":9101,"acquired_date":"2026-05-01","cost_cents":1}`, 201))
	res = a.request(http.MethodGet, assetsURL, otherKey.Plaintext, "", "", 200)
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if list.Meta.Total != 1 || list.Data[0].ID != otherAsset.ID {
		t.Fatalf("tenant list leaked rows: %+v", list)
	}
}

func TestAssetMigrationAddsV1FieldsAndKeepsPublicIDs(t *testing.T) {
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ClearBootstrap() })
	app.Settings().Logs.MaxDays = 0

	const phaseFile = "1795700032_phase4_assets.go"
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
		t.Fatal("asset migration was not registered")
	}
	if _, err := core.NewMigrationsRunner(app, before).Up(); err != nil {
		t.Fatal(err)
	}

	companyCol, err := app.FindCollectionByNameOrId("companies")
	if err != nil {
		t.Fatal(err)
	}
	company := core.NewRecord(companyCol)
	company.Set("name", "legacy")
	company.Set("slug", "legacy-assets")
	company.Set("active", true)
	company.Set("currency_code", "CAD")
	company.Set("timezone", "UTC")
	company.Set("fiscal_year_start_month", 1)
	if err := app.Save(company); err != nil {
		t.Fatal(err)
	}
	accounts, err := app.FindCollectionByNameOrId("accounts")
	if err != nil {
		t.Fatal(err)
	}
	account := core.NewRecord(accounts)
	account.Set("public_id", 1)
	account.Set("company", company.Id)
	account.Set("code", "1800")
	account.Set("name", "Equipment")
	account.Set("type", "asset")
	account.Set("subtype", "fixed_asset")
	account.Set("normal_balance", "debit")
	account.Set("is_active", true)
	if err := app.Save(account); err != nil {
		t.Fatal(err)
	}

	assetCol, err := app.FindCollectionByNameOrId(ledger.CollectionAssets)
	if err != nil {
		t.Fatal(err)
	}
	if assetCol.Fields.GetByName("disposed_at") != nil || assetCol.Fields.GetByName("disposal_notes") != nil ||
		assetCol.Fields.GetByName("notes") != nil || assetCol.Fields.GetByName("is_active") != nil {
		t.Fatal("v1 asset fields exist before the asset migration")
	}
	if serial := assetCol.Fields.GetByName("serial_number").(*core.TextField); serial.Max != 120 {
		t.Fatalf("serial_number max before migration = %d, want 120", serial.Max)
	}
	legacy := core.NewRecord(assetCol)
	legacy.Set("public_id", 42)
	legacy.Set("company", company.Id)
	legacy.Set("asset_no", "AST-000042")
	legacy.Set("name", "Imported truck")
	legacy.Set("asset_account", account.Id)
	legacy.Set("acquired_date", "2025-01-01")
	legacy.Set("cost_cents", 100000)
	legacy.Set("salvage_value_cents", 0)
	legacy.Set("accumulated_depreciation_cents", 0)
	legacy.Set("status", "active")
	if err := app.Save(legacy); err != nil {
		t.Fatal(err)
	}

	if _, err := core.NewMigrationsRunner(app, upgrade).Up(); err != nil {
		t.Fatal(err)
	}
	if err := app.ReloadCachedCollections(); err != nil {
		t.Fatal(err)
	}
	assetCol, err = app.FindCollectionByNameOrId(ledger.CollectionAssets)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"disposed_at", "disposal_notes", "notes", "is_active"} {
		if assetCol.Fields.GetByName(field) == nil {
			t.Fatalf("asset migration did not add %s", field)
		}
	}
	if serial := assetCol.Fields.GetByName("serial_number").(*core.TextField); serial.Max != 255 {
		t.Fatalf("serial_number max after migration = %d, want 255", serial.Max)
	}
	status := assetCol.Fields.GetByName("status").(*core.SelectField)
	for _, value := range []string{"in-service", "sold", "lost", "active", "fully_depreciated", "disposed"} {
		found := false
		for _, candidate := range status.Values {
			if candidate == value {
				found = true
			}
		}
		if !found {
			t.Fatalf("status values missing %q: %v", value, status.Values)
		}
	}
	for _, index := range []string{"idx_assets_company_status", "idx_assets_company_category"} {
		found := false
		for _, candidate := range assetCol.Indexes {
			if strings.Contains(candidate, index) {
				found = true
			}
		}
		if !found {
			t.Fatalf("asset index %s missing: %v", index, assetCol.Indexes)
		}
	}

	stored, err := app.FindRecordById(ledger.CollectionAssets, legacy.Id)
	if err != nil {
		t.Fatal(err)
	}
	if stored.GetInt64("public_id") != 42 || stored.GetString("name") != "Imported truck" || !stored.GetBool("is_active") ||
		stored.GetString("disposed_at") != "" || stored.GetString("notes") != "" {
		t.Fatalf("migration changed identity or defaults: public_id=%d name=%q active=%v disposed=%q notes=%q",
			stored.GetInt64("public_id"), stored.GetString("name"), stored.GetBool("is_active"),
			stored.GetString("disposed_at"), stored.GetString("notes"))
	}

	if _, err := core.NewMigrationsRunner(app, upgrade).Down(1); err != nil {
		t.Fatal(err)
	}
	if err := app.ReloadCachedCollections(); err != nil {
		t.Fatal(err)
	}
	assetCol, err = app.FindCollectionByNameOrId(ledger.CollectionAssets)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"disposed_at", "disposal_notes", "notes", "is_active"} {
		if assetCol.Fields.GetByName(field) != nil {
			t.Fatalf("down migration left %s in place", field)
		}
	}
	if serial := assetCol.Fields.GetByName("serial_number").(*core.TextField); serial.Max != 120 {
		t.Fatalf("serial_number max after down = %d, want 120", serial.Max)
	}
	stored, err = app.FindRecordById(ledger.CollectionAssets, legacy.Id)
	if err != nil || stored.GetInt64("public_id") != 42 || stored.GetString("name") != "Imported truck" {
		t.Fatalf("down migration changed the asset identity: %v", err)
	}

	if _, err := core.NewMigrationsRunner(app, upgrade).Up(); err != nil {
		t.Fatal(err)
	}
	if err := app.ReloadCachedCollections(); err != nil {
		t.Fatal(err)
	}
	stored, err = app.FindRecordById(ledger.CollectionAssets, legacy.Id)
	if err != nil || stored.GetInt64("public_id") != 42 || !stored.GetBool("is_active") {
		t.Fatalf("re-applying the migration did not restore defaults: %v", err)
	}
}
