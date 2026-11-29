package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("assets")
		if err != nil {
			return err
		}
		col.Fields.Add(
			&core.SelectField{Name: "source_type", Values: []string{"bill", "cheque", "journal_entry"}},
			&core.NumberField{Name: "source_id", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(maxSafeNumber)},
		)
		return app.Save(col)
	}, func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("assets")
		if err != nil {
			return err
		}
		col.Fields.RemoveByName("source_type")
		col.Fields.RemoveByName("source_id")
		return app.Save(col)
	})
}
