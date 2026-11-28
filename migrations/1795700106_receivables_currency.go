package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		return changeReceivablesCurrency(app, true)
	}, func(app core.App) error {
		return changeReceivablesCurrency(app, false)
	})
}

func changeReceivablesCurrency(app core.App, add bool) error {
	for _, name := range []string{"invoices", "credit_memos", "customer_receipts"} {
		col, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			return err
		}
		amount := "home_total_cents"
		if name == "customer_receipts" {
			amount = "home_amount_cents"
		}
		if add {
			col.Fields.Add(
				&core.TextField{Name: "currency_code", Max: 3, Pattern: "^[A-Z]{3}$"},
				&core.TextField{Name: "fx_rate", Max: 19, Pattern: `^[0-9]{1,10}(\.[0-9]{1,8})?$`},
				centsField(amount, true),
			)
		} else {
			for _, field := range []string{"currency_code", "fx_rate", amount} {
				col.Fields.RemoveByName(field)
			}
		}
		if err := app.Save(col); err != nil {
			return err
		}
	}
	return nil
}
