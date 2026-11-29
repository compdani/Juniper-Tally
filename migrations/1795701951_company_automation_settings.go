package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// 1795701951 adds the company-level automation switches Laravel's
// companies.edit page owns:
//   - auto_apply_customer_credits (2026_05_20_212523) defaults off;
//   - require_two_factor (2026_06_07_000001) defaults off and only asks owners
//     and admins of the company for the native staff MFA session.
func init() {
	m.Register(func(app core.App) error {
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		for _, field := range []core.Field{
			&core.BoolField{Name: "auto_apply_customer_credits"},
			&core.BoolField{Name: "require_two_factor"},
		} {
			if companies.Fields.GetByName(field.GetName()) == nil {
				companies.Fields.Add(field)
			}
		}
		if err := app.Save(companies); err != nil {
			return err
		}
		return nil
	}, func(app core.App) error {
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		companies.Fields.RemoveByName("auto_apply_customer_credits")
		companies.Fields.RemoveByName("require_two_factor")
		return app.Save(companies)
	})
}
