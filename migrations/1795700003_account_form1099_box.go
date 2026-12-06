package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		accounts, err := app.FindCollectionByNameOrId("accounts")
		if err != nil {
			return err
		}
		accounts.Fields.Add(&core.TextField{
			Name: "form1099_box", Pattern: "^(nec_1|misc_1|misc_2|misc_3|misc_6|misc_10)$",
		})
		return app.Save(accounts)
	}, func(app core.App) error {
		accounts, err := app.FindCollectionByNameOrId("accounts")
		if err != nil {
			return err
		}
		accounts.Fields.RemoveByName("form1099_box")
		return app.Save(accounts)
	})
}
