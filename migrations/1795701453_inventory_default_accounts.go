package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Inventory settings store the company defaults used when creating items:
// the inventory asset and COGS accounts. Laravel keeps them as nullable
// company foreign keys; deleting an account clears the pointer.
func init() {
	m.Register(func(app core.App) error {
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		accounts, err := app.FindCollectionByNameOrId("accounts")
		if err != nil {
			return err
		}
		added := false
		for _, name := range []string{"default_inventory_asset_account", "default_cogs_account"} {
			if companies.Fields.GetByName(name) == nil {
				companies.Fields.Add(singleRelation(name, accounts.Id, false))
				added = true
			}
		}
		if !added {
			return nil
		}
		return app.Save(companies)
	}, func(app core.App) error {
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		companies.Fields.RemoveByName("default_inventory_asset_account")
		companies.Fields.RemoveByName("default_cogs_account")
		return app.Save(companies)
	})
}
