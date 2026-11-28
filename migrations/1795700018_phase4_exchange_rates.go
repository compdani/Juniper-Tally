package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

const (
	// exchangeRateCurrencyPattern enforces canonical 3-letter uppercase ISO 4217 codes.
	exchangeRateCurrencyPattern = `^[A-Z]{3}$`

	// positiveExchangeRatePattern enforces strictly positive decimal(18,8) text:
	// up to 10 whole digits and up to 8 fractional digits, with at least one non-zero digit.
	positiveExchangeRatePattern = `^(?:[1-9][0-9]{0,9}(?:\.[0-9]{1,8})?|0\.(?:[1-9][0-9]{0,7}|0[1-9][0-9]{0,6}|00[1-9][0-9]{0,5}|000[1-9][0-9]{0,4}|0000[1-9][0-9]{0,3}|00000[1-9][0-9]{0,2}|000000[1-9][0-9]?|0000000[1-9]))$`
)

var exchangeRateSources = []string{"api", "manual", "opening"}

func init() {
	m.Register(func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return fmt.Errorf("find companies collection: %w", err)
		}

		// Locked collection: every List/View/Create/Update/Delete rule stays nil.
		// Shared/global provider rows leave `company` empty ('') while per-company
		// overrides set `company` to the tenant record ID, so Go lookup code in
		// internal/ledger enforces tenant isolation and precedence explicitly.
		col := core.NewBaseCollection("exchange_rates")
		col.Fields.Add(
			&core.RelationField{
				Name:          "company",
				CollectionId:  companies.Id,
				Required:      false,
				MaxSelect:     1,
				CascadeDelete: true,
			},
			&core.TextField{
				Name:     "base_code",
				Required: true,
				Min:      3,
				Max:      3,
				Pattern:  exchangeRateCurrencyPattern,
			},
			&core.TextField{
				Name:     "quote_code",
				Required: true,
				Min:      3,
				Max:      3,
				Pattern:  exchangeRateCurrencyPattern,
			},
			&core.TextField{
				Name:     "rate",
				Required: true,
				Max:      20,
				Pattern:  positiveExchangeRatePattern,
			},
			&core.TextField{
				Name:     "rate_date",
				Required: true,
				Max:      10,
				Pattern:  isoDatePattern,
			},
			&core.SelectField{
				Name:      "source",
				Values:    exchangeRateSources,
				Required:  true,
				MaxSelect: 1,
			},
			&core.TextField{
				Name: "provider",
				Max:  64,
			},
			&core.DateField{
				Name: "fetched_at",
			},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)

		// Uniqueness mirrors Laravel's exchange_rates_pair_unique. Because PocketBase
		// stores an empty RelationField as '' rather than SQL NULL, this unique index
		// also prevents duplicate shared/global rows for the same pair, date, and source.
		col.AddIndex("idx_exchange_rates_pair_unique", true, "`company`, `base_code`, `quote_code`, `rate_date`, `source`", "")
		// Covers both tenant-scoped (company = :id) and shared/global (company = '')
		// as-of range lookups ordered by rate_date DESC.
		col.AddIndex("idx_exchange_rates_lookup", false, "`company`, `base_code`, `quote_code`, `rate_date`", "")
		// Mirrors Laravel's exchange_rates_lookup_idx for pair-wide queries.
		col.AddIndex("idx_exchange_rates_pair_date", false, "`base_code`, `quote_code`, `rate_date`", "")

		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("create exchange_rates collection: %w", err)
		}
		return nil
	}, func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("exchange_rates")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := txApp.Delete(col); err != nil {
			return fmt.Errorf("delete exchange_rates collection: %w", err)
		}
		return nil
	})
}
