package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// 1795701952 stores when an invoice was voided and by whom (Laravel's
// Invoice::casts and VoidInvoice).
func init() {
	m.Register(func(app core.App) error {
		invoices, err := app.FindCollectionByNameOrId("invoices")
		if err != nil {
			return err
		}
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		for _, field := range []core.Field{
			&core.DateField{Name: "voided_at"},
			singleRelation("voided_by_user", users.Id, false),
		} {
			if invoices.Fields.GetByName(field.GetName()) == nil {
				invoices.Fields.Add(field)
			}
		}
		if err := app.Save(invoices); err != nil {
			return err
		}
		return nil
	}, func(app core.App) error {
		invoices, err := app.FindCollectionByNameOrId("invoices")
		if err != nil {
			return err
		}
		for _, name := range []string{"voided_at", "voided_by_user"} {
			invoices.Fields.RemoveByName(name)
		}
		return app.Save(invoices)
	})
}
