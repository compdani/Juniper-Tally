package migrations

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

const (
	taxCodeAppliesToSaleOnly     = "sale_only"
	taxCodeAppliesToPurchaseOnly = "purchase_only"
	taxCodeAppliesToBoth         = "both"

	// decimalQuantityPattern allows four fractional digits. A three-decimal
	// basis-point rate is a percentage with five fractional digits: 997.125 bp
	// is exactly 9.97125 percent. The sign and integer width stay the same so
	// every rate the staff and QuickBooks paths already store still matches.
	taxCodeRatePattern = `^-?(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,5})?$`
)

func init() {
	m.Register(func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("tax_codes")
		if err != nil {
			return fmt.Errorf("find tax_codes collection: %w", err)
		}
		if err := widenTaxCodeFields(col); err != nil {
			return err
		}
		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("widen tax_codes fields: %w", err)
		}
		// Codes created before applies_to existed are usable on sales and
		// purchases. The column default is empty text, so backfill after the
		// column exists and before the select becomes required.
		if _, err := txApp.DB().NewQuery(`
			UPDATE tax_codes
			SET applies_to = {:both}
			WHERE applies_to IS NULL OR applies_to = ''
		`).Bind(dbx.Params{"both": taxCodeAppliesToBoth}).Execute(); err != nil {
			return fmt.Errorf("backfill tax_codes.applies_to: %w", err)
		}
		col, err = txApp.FindCollectionByNameOrId("tax_codes")
		if err != nil {
			return fmt.Errorf("reload tax_codes collection: %w", err)
		}
		appliesTo, ok := col.Fields.GetByName("applies_to").(*core.SelectField)
		if !ok || appliesTo == nil {
			return fmt.Errorf("tax_codes.applies_to is not a select field")
		}
		if !appliesTo.Required {
			appliesTo.Required = true
			if err := txApp.Save(col); err != nil {
				return fmt.Errorf("require tax_codes.applies_to: %w", err)
			}
		}
		return nil
	}, func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("tax_codes")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("find tax_codes collection: %w", err)
		}
		if err := taxCodeRowsFitLegacySchema(txApp); err != nil {
			return err
		}
		col.Fields.RemoveByName("applies_to")
		agency, ok := col.Fields.GetByName("tax_agency").(*core.RelationField)
		if !ok || agency == nil {
			return fmt.Errorf("tax_codes.tax_agency is not a relation")
		}
		agency.Required = true
		rate, ok := col.Fields.GetByName("rate").(*core.TextField)
		if !ok || rate == nil {
			return fmt.Errorf("tax_codes.rate is not text")
		}
		rate.Pattern = decimalQuantityPattern
		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("restore tax_codes field constraints: %w", err)
		}
		return nil
	})
}

// widenTaxCodeFields adds applies_to, makes the agency optional, and accepts
// five-decimal percentages. It does not rewrite public ids, codes, rates,
// companies, accounts, or journals.
func widenTaxCodeFields(col *core.Collection) error {
	if col.Fields.GetByName("applies_to") == nil {
		col.Fields.Add(&core.SelectField{
			Name:      "applies_to",
			Values:    []string{taxCodeAppliesToSaleOnly, taxCodeAppliesToPurchaseOnly, taxCodeAppliesToBoth},
			MaxSelect: 1,
		})
	}
	agency, ok := col.Fields.GetByName("tax_agency").(*core.RelationField)
	if !ok || agency == nil {
		return fmt.Errorf("tax_codes.tax_agency is not a relation")
	}
	agency.Required = false
	rate, ok := col.Fields.GetByName("rate").(*core.TextField)
	if !ok || rate == nil {
		return fmt.Errorf("tax_codes.rate is not text")
	}
	rate.Pattern = taxCodeRatePattern
	return nil
}

// taxCodeRowsFitLegacySchema refuses to drop direction, five-decimal rates, or
// a missing agency that migration 0011 cannot store.
func taxCodeRowsFitLegacySchema(txApp core.App) error {
	var directed int
	if err := txApp.DB().NewQuery(`
		SELECT COUNT(*) FROM tax_codes
		WHERE applies_to NOT IN ('', {:both})
	`).Bind(dbx.Params{"both": taxCodeAppliesToBoth}).Row(&directed); err != nil {
		return fmt.Errorf("count directed tax codes: %w", err)
	}
	if directed > 0 {
		return fmt.Errorf("tax_codes has %d rows whose applies_to is not both", directed)
	}
	var unassigned int
	if err := txApp.DB().NewQuery(`
		SELECT COUNT(*) FROM tax_codes
		WHERE tax_agency IS NULL OR tax_agency = ''
	`).Row(&unassigned); err != nil {
		return fmt.Errorf("count tax codes without an agency: %w", err)
	}
	if unassigned > 0 {
		return fmt.Errorf("tax_codes has %d rows without a tax agency", unassigned)
	}
	var rates []string
	if err := txApp.DB().NewQuery("SELECT rate FROM tax_codes").Column(&rates); err != nil {
		return fmt.Errorf("list tax code rates: %w", err)
	}
	legacy := regexp.MustCompile(decimalQuantityPattern)
	for _, rate := range rates {
		if !legacy.MatchString(strings.TrimSpace(rate)) {
			return fmt.Errorf("tax_codes.rate %q does not fit the four-decimal pattern", rate)
		}
	}
	return nil
}
