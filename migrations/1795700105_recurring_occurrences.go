package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

const recurringOccurrences = "ll_recurring_occurrences"

func init() {
	m.Register(func(app core.App) error {
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		col := core.NewBaseCollection(recurringOccurrences)
		col.Fields.Add(
			singleRelation("company", companies.Id, true),
			&core.SelectField{Name: "schedule_kind", Required: true, Values: []string{"recurring_documents", "recurring_journal_entries"}},
			&core.TextField{Name: "schedule_id", Required: true, Max: 30},
			&core.TextField{Name: "scheduled_on", Required: true, Max: 10, Pattern: isoDatePattern},
		)
		col.AddIndex("idx_ll_recurring_occurrences_schedule_date", true, "company, schedule_kind, schedule_id, scheduled_on", "")
		return app.Save(col)
	}, func(app core.App) error {
		col, err := app.FindCollectionByNameOrId(recurringOccurrences)
		if err != nil {
			return err
		}
		return app.Delete(col)
	})
}
