package migrations_test

import (
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func TestBillMulticurrencyMigrationUpLockedAndReversible(t *testing.T) {
	app := newFreshApp(t)
	const previous = "1795700035_phase4_expenses.go"
	const migration = "1795700036_phase4_bill_multicurrency.go"

	var throughPrevious core.MigrationsList
	var billFXMigration *core.Migration
	foundPrevious := false
	foundBillFX := false
	for _, item := range core.AppMigrations.Items() {
		if item.File == migration {
			billFXMigration = item
			foundBillFX = true
			continue
		}
		if !foundPrevious {
			throughPrevious.Add(item)
			if item.File == previous {
				foundPrevious = true
			}
		}
	}
	if !foundPrevious || !foundBillFX {
		t.Fatalf("migration list missing %s or %s", previous, migration)
	}

	runner := core.NewMigrationsRunner(app, throughPrevious)
	if _, err := runner.Up(); err != nil {
		t.Fatalf("apply migrations through expenses: %v", err)
	}

	var withBillFX core.MigrationsList
	for _, item := range throughPrevious.Items() {
		withBillFX.Add(item)
	}
	withBillFX.Add(billFXMigration)

	runner = core.NewMigrationsRunner(app, withBillFX)
	applied, err := runner.Up()
	if err != nil {
		t.Fatalf("apply bill multicurrency migration: %v", err)
	}
	if len(applied) != 1 || applied[0] != migration {
		t.Fatalf("applied = %v, want [%s]", applied, migration)
	}
	if reapplied, err := runner.Up(); err != nil || len(reapplied) != 0 {
		t.Fatalf("idempotent re-up = %v, err=%v", reapplied, err)
	}
	if err := app.ReloadCachedCollections(); err != nil {
		t.Fatalf("reload cached collections: %v", err)
	}

	// Verify company_currencies is a locked base collection with expected relations and fields.
	cc, err := app.FindCollectionByNameOrId("company_currencies")
	if err != nil {
		t.Fatalf("find company_currencies collection: %v", err)
	}
	if cc.Type != core.CollectionTypeBase {
		t.Fatalf("company_currencies type = %q, want base", cc.Type)
	}
	if cc.ListRule != nil || cc.ViewRule != nil || cc.CreateRule != nil || cc.UpdateRule != nil || cc.DeleteRule != nil {
		t.Fatalf("company_currencies must stay locked (all API rules nil)")
	}
	if compRel, ok := cc.Fields.GetByName("company").(*core.RelationField); !ok || !compRel.Required || !compRel.CascadeDelete {
		t.Fatalf("company_currencies.company must be required cascading relation: %#v", compRel)
	}
	for _, relName := range []string{"ar_account", "ap_account", "gain_loss_account"} {
		rel, ok := cc.Fields.GetByName(relName).(*core.RelationField)
		if !ok || rel.Required || rel.CascadeDelete {
			t.Fatalf("company_currencies.%s must be optional non-cascading relation: %#v", relName, rel)
		}
	}
	for _, fieldName := range []string{"company", "currency_code", "is_home", "is_active", "ar_account", "ap_account", "gain_loss_account"} {
		if cc.Fields.GetByName(fieldName) == nil {
			t.Fatalf("company_currencies missing field %q", fieldName)
		}
	}
	assertHasIndexContaining(t, cc, "idx_company_currencies_company_code")
	assertHasIndexContaining(t, cc, "idx_company_currencies_company_active")

	// Verify contacts.currency_code and bills FX columns exist and remain optional.
	contacts, err := app.FindCollectionByNameOrId("contacts")
	if err != nil {
		t.Fatalf("find contacts collection: %v", err)
	}
	if f, ok := contacts.Fields.GetByName("currency_code").(*core.TextField); !ok || f.Required || f.Max != 3 {
		t.Fatalf("unexpected contacts.currency_code field: %#v", contacts.Fields.GetByName("currency_code"))
	}

	bills, err := app.FindCollectionByNameOrId("bills")
	if err != nil {
		t.Fatalf("find bills collection: %v", err)
	}
	for _, fieldName := range []string{"currency_code", "fx_rate", "has_home_total_cents", "home_total_cents"} {
		if bills.Fields.GetByName(fieldName) == nil {
			t.Fatalf("bills missing field %q", fieldName)
		}
	}

	// Verify field validation: empty strings allowed on home contacts/bills, malformed values rejected.
	companiesCol, err := app.FindCollectionByNameOrId("companies")
	if err != nil {
		t.Fatalf("find companies: %v", err)
	}
	compRec := core.NewRecord(companiesCol)
	compRec.Set("name", "FX Test Co")
	compRec.Set("slug", "fx-test-co")
	compRec.Set("active", true)
	compRec.Set("currency_code", "CAD")
	compRec.Set("fiscal_year_start_month", 1)
	if err := app.Save(compRec); err != nil {
		t.Fatalf("save test company: %v", err)
	}

	homeContact := core.NewRecord(contacts)
	homeContact.Set("public_id", 1)
	homeContact.Set("company", compRec.Id)
	homeContact.Set("display_name", "Home Vendor")
	homeContact.Set("is_vendor", true)
	if err := app.Save(homeContact); err != nil {
		t.Fatalf("save home contact with empty currency_code: %v", err)
	}

	badContact := core.NewRecord(contacts)
	badContact.Set("public_id", 2)
	badContact.Set("company", compRec.Id)
	badContact.Set("display_name", "Bad Vendor")
	badContact.Set("is_vendor", true)
	badContact.Set("currency_code", "usd")
	if err := app.Save(badContact); err == nil {
		t.Fatal("expected lowercase contacts.currency_code to fail schema validation")
	}

	homeBill := core.NewRecord(bills)
	homeBill.Set("public_id", 1)
	homeBill.Set("company", compRec.Id)
	homeBill.Set("contact", homeContact.Id)
	homeBill.Set("bill_type", "vendor")
	homeBill.Set("bill_no", "BILL-HOME-1")
	homeBill.Set("bill_date", "2026-03-01")
	homeBill.Set("due_date", "2026-03-31")
	homeBill.Set("status", "draft")
	homeBill.Set("subtotal_cents", 1000)
	homeBill.Set("tax_cents", 0)
	homeBill.Set("total_cents", 1000)
	if err := app.Save(homeBill); err != nil {
		t.Fatalf("save home bill with empty FX fields: %v", err)
	}

	badBill := core.NewRecord(bills)
	badBill.Set("public_id", 2)
	badBill.Set("company", compRec.Id)
	badBill.Set("contact", homeContact.Id)
	badBill.Set("bill_type", "vendor")
	badBill.Set("bill_no", "BILL-BAD-RATE")
	badBill.Set("bill_date", "2026-03-01")
	badBill.Set("due_date", "2026-03-31")
	badBill.Set("status", "draft")
	badBill.Set("subtotal_cents", 1000)
	badBill.Set("tax_cents", 0)
	badBill.Set("total_cents", 1000)
	badBill.Set("currency_code", "USD")
	badBill.Set("fx_rate", "0")
	if err := app.Save(badBill); err == nil {
		t.Fatal("expected zero bills.fx_rate to fail schema validation")
	}

	ccRec1 := core.NewRecord(cc)
	ccRec1.Set("company", compRec.Id)
	ccRec1.Set("currency_code", "USD")
	ccRec1.Set("is_home", false)
	ccRec1.Set("is_active", true)
	if err := app.Save(ccRec1); err != nil {
		t.Fatalf("save company_currencies USD: %v", err)
	}
	ccDup := core.NewRecord(cc)
	ccDup.Set("company", compRec.Id)
	ccDup.Set("currency_code", "USD")
	ccDup.Set("is_home", false)
	ccDup.Set("is_active", true)
	if err := app.Save(ccDup); err == nil {
		t.Fatal("expected duplicate (company, currency_code) to fail unique index")
	}

	// Reversing the migration removes company_currencies and the added fields cleanly.
	reverted, err := runner.Down(1)
	if err != nil {
		t.Fatalf("down bill multicurrency migration: %v", err)
	}
	if len(reverted) != 1 || reverted[0] != migration {
		t.Fatalf("reverted = %v, want [%s]", reverted, migration)
	}
	if err := app.ReloadCachedCollections(); err != nil {
		t.Fatalf("reload cached collections after down: %v", err)
	}
	if _, err := app.FindCollectionByNameOrId("company_currencies"); err == nil {
		t.Fatal("company_currencies still exists after Down(1)")
	}
	contactsAfter, err := app.FindCollectionByNameOrId("contacts")
	if err != nil {
		t.Fatalf("find contacts after down: %v", err)
	}
	if contactsAfter.Fields.GetByName("currency_code") != nil {
		t.Fatal("contacts.currency_code still exists after Down(1)")
	}
	billsAfter, err := app.FindCollectionByNameOrId("bills")
	if err != nil {
		t.Fatalf("find bills after down: %v", err)
	}
	for _, fieldName := range []string{"currency_code", "fx_rate", "has_home_total_cents", "home_total_cents"} {
		if billsAfter.Fields.GetByName(fieldName) != nil {
			t.Fatalf("bills.%s still exists after Down(1)", fieldName)
		}
	}
}
