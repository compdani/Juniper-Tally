package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Payroll was the one Laravel module switch missing from companies in the port.
// Laravel gates payroll navigation and routes per company with the
// features_payroll opt-in (Canada-only there); the US port ships generic payroll,
// so it is on by default for existing and new companies while the switch stays
// editable on the company settings page.
func init() {
	m.Register(func(app core.App) error {
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		if companies.Fields.GetByName("features_payroll") == nil {
			companies.Fields.Add(&core.BoolField{Name: "features_payroll"})
			if err := app.Save(companies); err != nil {
				return err
			}
		}
		_, err = app.DB().NewQuery(`UPDATE companies SET features_payroll = true`).Execute()
		return err
	}, func(app core.App) error {
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		companies.Fields.RemoveByName("features_payroll")
		return app.Save(companies)
	})
}
