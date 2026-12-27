package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// payroll_roles marks the accounts payroll posts to by default. Payroll used to
// find them by number, but several setup charts use those numbers for other
// accounts. Payroll marks an account the first time it needs it.
func init() {
	m.Register(func(app core.App) error {
		accounts, err := app.FindCollectionByNameOrId("accounts")
		if err != nil {
			return err
		}
		accounts.Fields.Add(&core.TextField{Name: "payroll_roles", Max: 200})
		return app.Save(accounts)
	}, func(app core.App) error {
		accounts, err := app.FindCollectionByNameOrId("accounts")
		if err != nil {
			return err
		}
		accounts.Fields.RemoveByName("payroll_roles")
		return app.Save(accounts)
	})
}
