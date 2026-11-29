package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Laravel stores one lock date plus a lock_mode switch: "block" refuses a
// posting on or before the date, while "warn" asks the user to confirm. The
// port already had lock_date (always blocking) and a separate advisory
// warn_date; this adds the mode so closed-period behaviour matches Laravel.
// Existing companies keep the strict "block" behaviour.
func init() {
	m.Register(func(app core.App) error {
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		if companies.Fields.GetByName("lock_mode") == nil {
			companies.Fields.Add(&core.SelectField{
				Name:      "lock_mode",
				Values:    []string{"block", "warn"},
				MaxSelect: 1,
			})
			if err := app.Save(companies); err != nil {
				return err
			}
		}
		_, err = app.DB().NewQuery(`UPDATE companies SET lock_mode = 'block' WHERE COALESCE(lock_mode, '') = ''`).Execute()
		return err
	}, func(app core.App) error {
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		companies.Fields.RemoveByName("lock_mode")
		return app.Save(companies)
	})
}
