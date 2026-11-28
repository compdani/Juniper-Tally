package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		return changePaymentFundingCurrency(app, true)
	}, func(app core.App) error {
		return changePaymentFundingCurrency(app, false)
	})
}

func changePaymentFundingCurrency(app core.App, add bool) error {
	for _, name := range []string{"customer_receipts", "bill_payments"} {
		col, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			return err
		}
		if add {
			col.Fields.Add(
				centsField("funding_amount_cents", false),
				&core.TextField{Name: "funding_currency_code", Max: 3, Pattern: "^[A-Z]{3}$"},
				&core.TextField{Name: "funding_fx_rate", Max: 19, Pattern: `^[0-9]{1,10}(\.[0-9]{1,8})?$`},
			)
		} else {
			for _, field := range []string{"funding_amount_cents", "funding_currency_code", "funding_fx_rate"} {
				col.Fields.RemoveByName(field)
			}
		}
		if err := app.Save(col); err != nil {
			return err
		}
	}
	return nil
}
