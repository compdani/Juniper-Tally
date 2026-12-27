package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// tax_after_discount marks invoices whose sales tax is charged on the price
// after the whole-invoice discount. Existing invoices stay unmarked, so the
// posted ones keep their totals.
func init() {
	m.Register(func(app core.App) error {
		invoices, err := app.FindCollectionByNameOrId("invoices")
		if err != nil {
			return err
		}
		invoices.Fields.Add(&core.BoolField{Name: "tax_after_discount"})
		return app.Save(invoices)
	}, func(app core.App) error {
		invoices, err := app.FindCollectionByNameOrId("invoices")
		if err != nil {
			return err
		}
		invoices.Fields.RemoveByName("tax_after_discount")
		return app.Save(invoices)
	})
}
