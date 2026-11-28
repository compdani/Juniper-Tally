package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		col := core.NewBaseCollection("report_email_schedules")
		for _, name := range []struct {
			field, collection string
			required          bool
		}{
			{"company", "companies", true}, {"user", "users", false},
		} {
			target, err := app.FindCollectionByNameOrId(name.collection)
			if err != nil {
				return err
			}
			col.Fields.Add(singleRelation(name.field, target.Id, name.required))
		}
		// Keep target IDs after deletion so the scheduler can pause and explain
		// why delivery stopped. All target reads also check company and owner.
		col.Fields.Add(
			&core.TextField{Name: "report", Max: 30},
			&core.TextField{Name: "group", Max: 30},
			&core.JSONField{Name: "recipients", Required: true, MaxSize: 8192},
			&core.TextField{Name: "subject", Max: 255},
			&core.TextField{Name: "body", Max: 5000},
			&core.BoolField{Name: "attach_xlsx"},
			&core.BoolField{Name: "is_active"},
			&core.TextField{Name: "paused_reason", Max: 255},
			&core.SelectField{Name: "frequency", Required: true, Values: []string{"weekly", "monthly", "quarterly", "semi_annual", "annual"}},
			&core.SelectField{Name: "day_anchor", Required: true, Values: []string{"day_of_month", "last_day", "last_business_day"}},
			&core.SelectField{Name: "end_type", Required: true, Values: []string{"never", "on_date", "after_occurrences"}},
			&core.NumberField{Name: "day_of_month", Min: numberLimit(0), Max: numberLimit(31), OnlyInt: true},
			&core.NumberField{Name: "max_occurrences", Min: numberLimit(0), Max: numberLimit(10000), OnlyInt: true},
			&core.NumberField{Name: "occurrences_generated", Min: numberLimit(0), OnlyInt: true},
			&core.NumberField{Name: "revision", Min: numberLimit(1), OnlyInt: true, Required: true},
			&core.TextField{Name: "start_date", Required: true, Max: 10, Pattern: isoDatePattern},
			&core.TextField{Name: "end_date", Max: 10, Pattern: isoDatePattern},
			&core.TextField{Name: "next_run_date", Max: 10, Pattern: isoDatePattern},
		)
		col.AddIndex("idx_report_email_schedules_due", false, "company, is_active, next_run_date", "")
		col.AddIndex("idx_report_email_schedules_target", true, `company, user, report, "group"`, "")
		return app.Save(col)
	}, func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("report_email_schedules")
		if err != nil {
			return err
		}
		return app.Delete(col)
	})
}
