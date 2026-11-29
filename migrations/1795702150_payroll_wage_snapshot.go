package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		items, err := app.FindCollectionByNameOrId("pay_run_items")
		if err != nil {
			return err
		}
		for _, relation := range []struct{ field, collection string }{
			{"class", "classifications"},
			{"location", "locations"},
			{"wage_expense_account", "accounts"},
		} {
			target, err := app.FindCollectionByNameOrId(relation.collection)
			if err != nil {
				return err
			}
			items.Fields.Add(singleRelation(relation.field, target.Id, false))
		}
		items.Fields.Add(&core.TextField{Name: "pay_basis", Max: 20})
		return app.Save(items)
	}, func(app core.App) error {
		items, err := app.FindCollectionByNameOrId("pay_run_items")
		if err != nil {
			return err
		}
		for _, field := range []string{"class", "location", "wage_expense_account", "pay_basis"} {
			items.Fields.RemoveByName(field)
		}
		return app.Save(items)
	})
}
