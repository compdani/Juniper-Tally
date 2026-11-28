package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

const currencyRevaluations = "currency_revaluations"

func init() {
	m.Register(func(app core.App) error {
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		journals, err := app.FindCollectionByNameOrId("journal_entries")
		if err != nil {
			return err
		}
		col := core.NewBaseCollection(currencyRevaluations)
		col.Fields.Add(
			publicIDField(),
			singleRelation("company", companies.Id, true),
			&core.TextField{Name: "as_of_date", Required: true, Max: 10, Pattern: isoDatePattern},
			&core.JSONField{Name: "rate_snapshot", Required: true, MaxSize: 65535},
			singleRelation("journal_entry", journals.Id, false),
			singleRelation("reversal_entry", journals.Id, false),
		)
		col.AddIndex("idx_currency_revaluations_public_id", true, "public_id", "")
		col.AddIndex("idx_currency_revaluations_company_date", true, "company, as_of_date", "")
		return app.Save(col)
	}, func(app core.App) error {
		col, err := app.FindCollectionByNameOrId(currencyRevaluations)
		if err != nil {
			return err
		}
		return app.Delete(col)
	})
}
