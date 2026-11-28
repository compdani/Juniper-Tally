package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return fmt.Errorf("find companies collection: %w", err)
		}
		accounts, err := txApp.FindCollectionByNameOrId("accounts")
		if err != nil {
			return fmt.Errorf("find accounts collection: %w", err)
		}
		contacts, err := txApp.FindCollectionByNameOrId("contacts")
		if err != nil {
			return fmt.Errorf("find contacts collection: %w", err)
		}
		bills, err := txApp.FindCollectionByNameOrId("bills")
		if err != nil {
			return fmt.Errorf("find bills collection: %w", err)
		}

		if err := createCompanyCurrenciesCollection(txApp, companies, accounts); err != nil {
			return err
		}
		if err := addContactCurrencyField(txApp, contacts); err != nil {
			return err
		}
		if err := addBillMulticurrencyFields(txApp, bills); err != nil {
			return err
		}
		return nil
	}, func(txApp core.App) error {
		if err := removeBillMulticurrencyFields(txApp); err != nil {
			return err
		}
		if err := removeContactCurrencyField(txApp); err != nil {
			return err
		}
		if err := deleteCompanyCurrenciesCollection(txApp); err != nil {
			return err
		}
		return nil
	})
}

func createCompanyCurrenciesCollection(txApp core.App, companies, accounts *core.Collection) error {
	if _, err := txApp.FindCollectionByNameOrId("company_currencies"); err == nil {
		return nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("lookup company_currencies collection: %w", err)
	}

	// Locked collection: every List/View/Create/Update/Delete rule stays nil.
	// Mirrors Laravel 2026_05_25_000002_create_company_currencies_table.php so
	// per-currency AR/AP control account mapping is strictly tenant-scoped and
	// server-controlled. Company cascades on delete; optional account links stay
	// non-cascading (nullOnDelete equivalent).
	company := singleRelation("company", companies.Id, true)
	company.CascadeDelete = true

	col := core.NewBaseCollection("company_currencies")
	col.Fields.Add(
		company,
		&core.TextField{
			Name:     "currency_code",
			Required: true,
			Min:      3,
			Max:      3,
			Pattern:  exchangeRateCurrencyPattern,
		},
		&core.BoolField{Name: "is_home"},
		&core.BoolField{Name: "is_active"},
		singleRelation("ar_account", accounts.Id, false),
		singleRelation("ap_account", accounts.Id, false),
		singleRelation("gain_loss_account", accounts.Id, false),
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)

	col.AddIndex("idx_company_currencies_company_code", true, "`company`, `currency_code`", "")
	col.AddIndex("idx_company_currencies_company_active", false, "`company`, `is_active`", "")

	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create company_currencies collection: %w", err)
	}
	return nil
}

func deleteCompanyCurrenciesCollection(txApp core.App) error {
	col, err := txApp.FindCollectionByNameOrId("company_currencies")
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find company_currencies collection: %w", err)
	}
	if err := txApp.Delete(col); err != nil {
		return fmt.Errorf("delete company_currencies collection: %w", err)
	}
	return nil
}

func addContactCurrencyField(txApp core.App, contacts *core.Collection) error {
	if contacts.Fields.GetByName("currency_code") != nil {
		return nil
	}
	// Empty text represents the company's home currency (Laravel NULL equivalent),
	// leaving every historical and native home contact untouched.
	contacts.Fields.Add(&core.TextField{
		Name:    "currency_code",
		Max:     3,
		Pattern: exchangeRateCurrencyPattern,
	})
	if err := txApp.Save(contacts); err != nil {
		return fmt.Errorf("add contacts.currency_code: %w", err)
	}
	return nil
}

func removeContactCurrencyField(txApp core.App) error {
	contacts, err := txApp.FindCollectionByNameOrId("contacts")
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find contacts collection: %w", err)
	}
	if contacts.Fields.GetByName("currency_code") == nil {
		return nil
	}
	contacts.Fields.RemoveByName("currency_code")
	if err := txApp.Save(contacts); err != nil {
		return fmt.Errorf("drop contacts.currency_code: %w", err)
	}
	return nil
}

func addBillMulticurrencyFields(txApp core.App, bills *core.Collection) error {
	changed := false
	if bills.Fields.GetByName("currency_code") == nil {
		bills.Fields.Add(&core.TextField{
			Name:    "currency_code",
			Max:     3,
			Pattern: exchangeRateCurrencyPattern,
		})
		changed = true
	}
	if bills.Fields.GetByName("fx_rate") == nil {
		bills.Fields.Add(&core.TextField{
			Name:    "fx_rate",
			Max:     20,
			Pattern: positiveExchangeRatePattern,
		})
		changed = true
	}
	if bills.Fields.GetByName("has_home_total_cents") == nil {
		bills.Fields.Add(&core.BoolField{Name: "has_home_total_cents"})
		changed = true
	}
	if bills.Fields.GetByName("home_total_cents") == nil {
		bills.Fields.Add(centsField("home_total_cents", true))
		changed = true
	}
	if !changed {
		return nil
	}
	if err := txApp.Save(bills); err != nil {
		return fmt.Errorf("add bills multicurrency fields: %w", err)
	}
	return nil
}

func removeBillMulticurrencyFields(txApp core.App) error {
	bills, err := txApp.FindCollectionByNameOrId("bills")
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find bills collection: %w", err)
	}
	changed := false
	for _, name := range []string{"home_total_cents", "has_home_total_cents", "fx_rate", "currency_code"} {
		if bills.Fields.GetByName(name) != nil {
			bills.Fields.RemoveByName(name)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if err := txApp.Save(bills); err != nil {
		return fmt.Errorf("drop bills multicurrency fields: %w", err)
	}
	return nil
}
