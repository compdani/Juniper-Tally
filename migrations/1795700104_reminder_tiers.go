package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

var reminderConsentFields = []struct{ collection, field string }{
	{"contacts", "reminder_emails_enabled"},
	{"invoices", "reminders_muted"},
}

func init() {
	m.Register(func(app core.App) error {
		for _, item := range reminderConsentFields {
			col, err := app.FindCollectionByNameOrId(item.collection)
			if err != nil {
				return err
			}
			col.Fields.Add(&core.BoolField{Name: item.field})
			if err := app.Save(col); err != nil {
				return err
			}
		}
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		col := core.NewBaseCollection("reminder_tiers")
		col.Fields.Add(
			singleRelation("company", companies.Id, true),
			&core.NumberField{Name: "offset_days", OnlyInt: true, Min: numberLimit(-365), Max: numberLimit(365)},
			&core.NumberField{Name: "tier_order", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(365)},
			&core.TextField{Name: "subject", Required: true, Max: 255},
			&core.TextField{Name: "body", Required: true, Max: longTextMax},
			&core.BoolField{Name: "is_active"},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true},
		)
		col.AddIndex("idx_reminder_tiers_company_order", false, "company, tier_order", "")
		return app.Save(col)
	}, func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("reminder_tiers")
		if err != nil {
			return err
		}
		if err := app.Delete(col); err != nil {
			return err
		}
		for _, item := range reminderConsentFields {
			col, err := app.FindCollectionByNameOrId(item.collection)
			if err != nil {
				return err
			}
			col.Fields.RemoveByName(item.field)
			if err := app.Save(col); err != nil {
				return err
			}
		}
		return nil
	})
}
