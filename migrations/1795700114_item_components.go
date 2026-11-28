package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		items, err := app.FindCollectionByNameOrId("items")
		if err != nil {
			return err
		}
		col := core.NewBaseCollection("item_components")
		parent := singleRelation("item", items.Id, true)
		parent.CascadeDelete = true
		col.Fields.Add(singleRelation("company", companies.Id, true), parent,
			singleRelation("component_item", items.Id, true),
			&core.TextField{Name: "quantity", Required: true, Max: 32, Pattern: decimalQuantityPattern},
			&core.NumberField{Name: "line_order", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(999)},
		)
		col.AddIndex("idx_item_components_item_order", true, "company, item, line_order", "")
		return app.Save(col)
	}, func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("item_components")
		if err != nil {
			return err
		}
		return app.Delete(col)
	})
}
