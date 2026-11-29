package migrations_test

import (
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func TestCompanyModuleFeatureMigrationBackfillsExistingCompanies(t *testing.T) {
	app := newFreshApp(t)
	runner := core.NewMigrationsRunner(app, core.AppMigrations)
	if _, err := runner.Up(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	// Reverting the module migration (and any migrations added after it)
	// restores the pre-switch schema so the company below models a tenant
	// created before the switches existed.
	for {
		reverted, err := runner.Down(1)
		if err != nil {
			t.Fatalf("revert module migration: %v", err)
		}
		if len(reverted) != 1 {
			t.Fatalf("reverted = %v", reverted)
		}
		if reverted[0] == "1795700750_company_module_features.go" {
			break
		}
	}
	if err := app.ReloadCachedCollections(); err != nil {
		t.Fatal(err)
	}

	companies, err := app.FindCollectionByNameOrId("companies")
	if err != nil {
		t.Fatal(err)
	}
	company := core.NewRecord(companies)
	company.Set("name", "Legacy Tenant")
	company.Set("slug", "legacy-tenant")
	company.Set("active", true)
	company.Set("fiscal_year_start_month", 1)
	company.Set("address_country", "US")
	company.Set("currency_code", "USD")
	if err := app.Save(company); err != nil {
		t.Fatalf("save legacy company: %v", err)
	}

	if _, err := runner.Up(); err != nil {
		t.Fatalf("reapply module migration: %v", err)
	}
	if err := app.ReloadCachedCollections(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := app.FindRecordById("companies", company.Id)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{
		"features_employees", "features_inventory", "features_fixed_assets",
		"features_estimates", "features_sales_orders", "features_purchase_orders",
		"features_recurring_invoices", "features_recurring_bills", "features_classes",
		"features_locations", "features_budgets",
	} {
		if !reloaded.GetBool(key) {
			t.Fatalf("existing company backfill left %s off", key)
		}
	}
}
