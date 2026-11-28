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
		assets, err := app.FindCollectionByNameOrId("assets")
		if err != nil {
			return err
		}
		journals, err := app.FindCollectionByNameOrId("journal_entries")
		if err != nil {
			return err
		}
		assets.Fields.Add(&core.BoolField{Name: "auto_depreciate"})
		if err := app.Save(assets); err != nil {
			return err
		}
		col := core.NewBaseCollection("asset_depreciation_entries")
		journal := singleRelation("journal_entry", journals.Id, true)
		journal.CascadeDelete = true
		col.Fields.Add(
			singleRelation("company", companies.Id, true),
			singleRelation("asset", assets.Id, true),
			journal,
			&core.TextField{Name: "period", Required: true, Max: 10, Pattern: isoDatePattern},
			centsField("amount_cents", true),
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		col.AddIndex("idx_asset_depreciation_entries_unique", true, "asset, period", "")
		col.AddIndex("idx_asset_depreciation_entries_company", false, "company, journal_entry", "")
		return app.Save(col)
	}, func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("asset_depreciation_entries")
		if err != nil {
			return err
		}
		if err := app.Delete(col); err != nil {
			return err
		}
		assets, err := app.FindCollectionByNameOrId("assets")
		if err != nil {
			return err
		}
		assets.Fields.RemoveByName("auto_depreciate")
		return app.Save(assets)
	})
}
