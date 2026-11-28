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
		users, err := txApp.FindCollectionByNameOrId("users")
		if err != nil {
			return fmt.Errorf("find users collection: %w", err)
		}
		billPayments, err := txApp.FindCollectionByNameOrId("bill_payments")
		if err != nil {
			return fmt.Errorf("find bill_payments collection: %w", err)
		}

		if err := addCompanyMulticurrencyFields(txApp, companies, accounts); err != nil {
			return err
		}
		if err := addBillPaymentMulticurrencyFields(txApp, billPayments, users); err != nil {
			return err
		}
		return nil
	}, func(txApp core.App) error {
		if err := removeBillPaymentMulticurrencyFields(txApp); err != nil {
			return err
		}
		if err := removeCompanyMulticurrencyFields(txApp); err != nil {
			return err
		}
		return nil
	})
}

func addCompanyMulticurrencyFields(txApp core.App, companies, accounts *core.Collection) error {
	// Mirrors Laravel 2026_05_25_000006_add_multicurrency_to_companies_table.php.
	// Optional non-cascading relations so single-currency companies stay clean
	// and deleting an account never cascades onto the company.
	changed := false
	if companies.Fields.GetByName("multicurrency_enabled") == nil {
		companies.Fields.Add(&core.BoolField{Name: "multicurrency_enabled"})
		changed = true
	}
	if companies.Fields.GetByName("exchange_gain_loss_account") == nil {
		companies.Fields.Add(singleRelation("exchange_gain_loss_account", accounts.Id, false))
		changed = true
	}
	if companies.Fields.GetByName("unrealized_gain_loss_account") == nil {
		companies.Fields.Add(singleRelation("unrealized_gain_loss_account", accounts.Id, false))
		changed = true
	}
	if !changed {
		return nil
	}
	if err := txApp.Save(companies); err != nil {
		return fmt.Errorf("add companies multicurrency fields: %w", err)
	}
	return nil
}

func removeCompanyMulticurrencyFields(txApp core.App) error {
	companies, err := txApp.FindCollectionByNameOrId("companies")
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find companies collection: %w", err)
	}
	changed := false
	for _, name := range []string{"unrealized_gain_loss_account", "exchange_gain_loss_account", "multicurrency_enabled"} {
		if companies.Fields.GetByName(name) != nil {
			companies.Fields.RemoveByName(name)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if err := txApp.Save(companies); err != nil {
		return fmt.Errorf("drop companies multicurrency fields: %w", err)
	}
	return nil
}

func addBillPaymentMulticurrencyFields(txApp core.App, billPayments, users *core.Collection) error {
	// Mirrors Laravel 2026_05_25_000005_add_currency_to_documents.php for
	// bill_payments (plus voided_at / voided_by_user audit columns matching
	// BillPaymentPoster::void and expenses). Empty currency_code represents
	// the company home currency (Laravel NULL equivalent) so existing home
	// and QuickBooks bill payments remain untouched.
	changed := false
	if billPayments.Fields.GetByName("currency_code") == nil {
		billPayments.Fields.Add(&core.TextField{
			Name:    "currency_code",
			Max:     3,
			Pattern: exchangeRateCurrencyPattern,
		})
		changed = true
	}
	if billPayments.Fields.GetByName("fx_rate") == nil {
		billPayments.Fields.Add(&core.TextField{
			Name:    "fx_rate",
			Max:     20,
			Pattern: positiveExchangeRatePattern,
		})
		changed = true
	}
	if billPayments.Fields.GetByName("has_home_amount_cents") == nil {
		billPayments.Fields.Add(&core.BoolField{Name: "has_home_amount_cents"})
		changed = true
	}
	if billPayments.Fields.GetByName("home_amount_cents") == nil {
		billPayments.Fields.Add(centsField("home_amount_cents", true))
		changed = true
	}
	if billPayments.Fields.GetByName("voided_at") == nil {
		billPayments.Fields.Add(&core.DateField{Name: "voided_at"})
		changed = true
	}
	if billPayments.Fields.GetByName("voided_by_user") == nil {
		billPayments.Fields.Add(singleRelation("voided_by_user", users.Id, false))
		changed = true
	}
	if !changed {
		return nil
	}
	if err := txApp.Save(billPayments); err != nil {
		return fmt.Errorf("add bill_payments multicurrency fields: %w", err)
	}
	return nil
}

func removeBillPaymentMulticurrencyFields(txApp core.App) error {
	billPayments, err := txApp.FindCollectionByNameOrId("bill_payments")
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find bill_payments collection: %w", err)
	}
	changed := false
	for _, name := range []string{
		"voided_by_user",
		"voided_at",
		"home_amount_cents",
		"has_home_amount_cents",
		"fx_rate",
		"currency_code",
	} {
		if billPayments.Fields.GetByName(name) != nil {
			billPayments.Fields.RemoveByName(name)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if err := txApp.Save(billPayments); err != nil {
		return fmt.Errorf("drop bill_payments multicurrency fields: %w", err)
	}
	return nil
}
