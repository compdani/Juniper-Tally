package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// companies.payroll_email_statements emails each employee their pay statement
// when a pay run is posted. pay_run_items.statement_emailed_at is when the last
// one was handed to the mail server.
func init() {
	each := func(app core.App, change func(company, item *core.Collection)) error {
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		items, err := app.FindCollectionByNameOrId("pay_run_items")
		if err != nil {
			return err
		}
		change(companies, items)
		if err := app.Save(companies); err != nil {
			return err
		}
		return app.Save(items)
	}
	m.Register(func(app core.App) error {
		return each(app, func(companies, items *core.Collection) {
			companies.Fields.Add(&core.BoolField{Name: "payroll_email_statements"})
			items.Fields.Add(&core.DateField{Name: "statement_emailed_at"})
		})
	}, func(app core.App) error {
		return each(app, func(companies, items *core.Collection) {
			companies.Fields.RemoveByName("payroll_email_statements")
			items.Fields.RemoveByName("statement_emailed_at")
		})
	})
}
