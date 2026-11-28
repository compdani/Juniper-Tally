package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("stock_adjustment_lines")
		if err != nil {
			return err
		}
		col.Fields.Add(&core.TextField{Name: "notes", Max: 1000})
		return app.Save(col)
	}, func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("stock_adjustment_lines")
		if err != nil {
			return err
		}
		col.Fields.RemoveByName("notes")
		return app.Save(col)
	})
}
