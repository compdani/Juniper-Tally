package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// 1795701955 adds the ordering Laravel stores on memorized reports and groups
// (sort_order, ReportEmailSchedule::last_sent_at). The saved-report screens
// list in this order instead of by name.
func init() {
	m.Register(func(app core.App) error {
		for _, name := range []string{"memorized_report_groups", "memorized_reports"} {
			col, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			if col.Fields.GetByName("sort_order") == nil {
				col.Fields.Add(&core.NumberField{Name: "sort_order", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(65535)})
				if err := app.Save(col); err != nil {
					return err
				}
			}
		}
		schedules, err := app.FindCollectionByNameOrId("report_email_schedules")
		if err != nil {
			return err
		}
		if schedules.Fields.GetByName("last_sent_at") == nil {
			schedules.Fields.Add(&core.DateField{Name: "last_sent_at"})
			if err := app.Save(schedules); err != nil {
				return err
			}
		}
		return nil
	}, func(app core.App) error {
		for _, name := range []string{"memorized_report_groups", "memorized_reports"} {
			col, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			col.Fields.RemoveByName("sort_order")
			if err := app.Save(col); err != nil {
				return err
			}
		}
		if schedules, err := app.FindCollectionByNameOrId("report_email_schedules"); err == nil {
			schedules.Fields.RemoveByName("last_sent_at")
			if err := app.Save(schedules); err != nil {
				return err
			}
		}
		return nil
	})
}
