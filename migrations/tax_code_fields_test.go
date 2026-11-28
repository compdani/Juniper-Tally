package migrations_test

import (
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func TestTaxCodeFieldMigrationBackfillsAndReverses(t *testing.T) {
	app := newFreshApp(t)
	const previous = "1795700019_phase4_payment_terms.go"
	const migration = "1795700020_phase4_tax_code_fields.go"

	var throughPrevious core.MigrationsList
	var taxCodeMigration *core.Migration
	foundPrevious := false
	foundTaxCodes := false
	for _, item := range core.AppMigrations.Items() {
		if item.File == migration {
			taxCodeMigration = item
			foundTaxCodes = true
			continue
		}
		if !foundPrevious {
			throughPrevious.Add(item)
			if item.File == previous {
				foundPrevious = true
			}
		}
	}
	if !foundPrevious || !foundTaxCodes {
		t.Fatalf("migration list missing %s or %s", previous, migration)
	}

	runner := core.NewMigrationsRunner(app, throughPrevious)
	if _, err := runner.Up(); err != nil {
		t.Fatalf("apply migrations through payment terms: %v", err)
	}
	if _, err := app.DB().NewQuery(`
		INSERT INTO tax_codes (
			id, public_id, company, tax_agency, code, name, rate,
			is_recoverable, is_active, created, updated
		) VALUES (
			'taxcodelegacy01', 1, 'companylegacy01', 'agencylegacy001',
			'GST', 'GST', '0.0500', 1, 1, '', ''
		)
	`).Execute(); err != nil {
		t.Fatalf("insert pre-migration tax code: %v", err)
	}

	var withField core.MigrationsList
	for _, item := range throughPrevious.Items() {
		withField.Add(item)
	}
	withField.Add(taxCodeMigration)
	runner = core.NewMigrationsRunner(app, withField)
	applied, err := runner.Up()
	if err != nil {
		t.Fatalf("apply tax code field migration: %v", err)
	}
	if len(applied) != 1 || applied[0] != migration {
		t.Fatalf("applied = %v", applied)
	}
	if err := app.ReloadCachedCollections(); err != nil {
		t.Fatal(err)
	}

	var appliesTo string
	var rate string
	var publicID int64
	if err := app.DB().NewQuery(`
		SELECT applies_to, rate, public_id FROM tax_codes WHERE id = 'taxcodelegacy01'
	`).Row(&appliesTo, &rate, &publicID); err != nil {
		t.Fatal(err)
	}
	if appliesTo != "both" || rate != "0.0500" || publicID != 1 {
		t.Fatalf("backfill changed identity or rate: applies_to=%q rate=%q public_id=%d", appliesTo, rate, publicID)
	}
	assertTaxCodeSchema(t, app, false, true, `^-?(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,5})?$`)

	if _, err := app.DB().NewQuery(`
		UPDATE tax_codes
		SET applies_to = 'sale_only', tax_agency = '', rate = '9.97125'
		WHERE id = 'taxcodelegacy01'
	`).Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Down(1); err == nil {
		t.Fatal("down succeeded while a row needed five decimals, no agency, and sale_only")
	}

	if _, err := app.DB().NewQuery(`
		UPDATE tax_codes
		SET applies_to = 'both', tax_agency = 'agencylegacy001', rate = '0.0500'
		WHERE id = 'taxcodelegacy01'
	`).Execute(); err != nil {
		t.Fatal(err)
	}
	reverted, err := runner.Down(1)
	if err != nil {
		t.Fatalf("down: %v", err)
	}
	if len(reverted) != 1 || reverted[0] != migration {
		t.Fatalf("reverted = %v", reverted)
	}
	if err := app.ReloadCachedCollections(); err != nil {
		t.Fatal(err)
	}
	assertTaxCodeSchema(t, app, true, false, `^-?(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$`)
	if err := app.DB().NewQuery("SELECT rate, public_id FROM tax_codes WHERE id = 'taxcodelegacy01'").Row(&rate, &publicID); err != nil {
		t.Fatal(err)
	}
	if rate != "0.0500" || publicID != 1 {
		t.Fatalf("down changed rate %q or public_id %d", rate, publicID)
	}

	reapplied, err := runner.Up()
	if err != nil {
		t.Fatalf("up after down: %v", err)
	}
	if len(reapplied) != 1 || reapplied[0] != migration {
		t.Fatalf("reapplied = %v", reapplied)
	}
	if err := app.ReloadCachedCollections(); err != nil {
		t.Fatal(err)
	}
	if err := app.DB().NewQuery("SELECT applies_to, rate FROM tax_codes WHERE id = 'taxcodelegacy01'").Row(&appliesTo, &rate); err != nil {
		t.Fatal(err)
	}
	if appliesTo != "both" || rate != "0.0500" {
		t.Fatalf("second up applies_to=%q rate=%q", appliesTo, rate)
	}
	assertTaxCodeSchema(t, app, false, true, `^-?(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,5})?$`)
}

func assertTaxCodeSchema(t *testing.T, app core.App, agencyRequired bool, hasAppliesTo bool, ratePattern string) {
	t.Helper()
	col, err := app.FindCollectionByNameOrId("tax_codes")
	if err != nil {
		t.Fatal(err)
	}
	agency, ok := col.Fields.GetByName("tax_agency").(*core.RelationField)
	if !ok || agency == nil || agency.Required != agencyRequired || agency.MaxSelect != 1 {
		t.Fatalf("tax_agency = %#v, required %v", col.Fields.GetByName("tax_agency"), agencyRequired)
	}
	rate, ok := col.Fields.GetByName("rate").(*core.TextField)
	if !ok || rate == nil || rate.Pattern != ratePattern {
		t.Fatalf("rate pattern = %q, want %s", ratePatternOf(col), ratePattern)
	}
	appliesTo := col.Fields.GetByName("applies_to")
	if hasAppliesTo {
		field, ok := appliesTo.(*core.SelectField)
		if !ok || field == nil || !field.Required || field.MaxSelect != 1 ||
			strings.Join(field.Values, ",") != "sale_only,purchase_only,both" {
			t.Fatalf("applies_to = %#v", appliesTo)
		}
		return
	}
	if appliesTo != nil {
		t.Fatalf("applies_to still present: %#v", appliesTo)
	}
}

func ratePatternOf(col *core.Collection) string {
	rate, ok := col.Fields.GetByName("rate").(*core.TextField)
	if !ok || rate == nil {
		return ""
	}
	return rate.Pattern
}
