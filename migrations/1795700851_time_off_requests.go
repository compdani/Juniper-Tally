package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// 1795700851 creates Laravel's time_off_requests table (see
// database/migrations/2026_06_11_121200_create_time_off_requests_table.php) and
// the time_entries.time_off_request_id link added by the same migration.
func init() {
	m.Register(func(app core.App) error {
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		contacts, err := app.FindCollectionByNameOrId("contacts")
		if err != nil {
			return err
		}
		policies, err := app.FindCollectionByNameOrId("time_off_policies")
		if err != nil {
			return err
		}
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}

		requests := core.NewBaseCollection("time_off_requests")
		requests.Fields.Add(
			publicIDField(),
			singleRelation("company", companies.Id, true),
			singleRelation("contact", contacts.Id, true),
			singleRelation("policy", policies.Id, true),
			&core.TextField{Name: "start_date", Required: true, Max: 10, Pattern: isoDatePattern},
			&core.TextField{Name: "end_date", Required: true, Max: 10, Pattern: isoDatePattern},
			&core.TextField{Name: "hours_per_day", Required: true, Max: 32, Pattern: decimalQuantityPattern},
			&core.TextField{Name: "total_hours", Required: true, Max: 32, Pattern: decimalQuantityPattern},
			&core.TextField{Name: "employee_note", Max: longTextMax},
			&core.SelectField{Name: "status", Required: true, MaxSelect: 1, Values: []string{"pending", "manager_approved", "approved", "denied", "cancelled"}},
			singleRelation("manager_decided_by_user", users.Id, false),
			&core.DateField{Name: "manager_decided_at"},
			&core.TextField{Name: "manager_note", Max: longTextMax},
			singleRelation("decided_by_user", users.Id, false),
			&core.DateField{Name: "decided_at"},
			&core.TextField{Name: "decision_note", Max: longTextMax},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		requests.AddIndex("idx_time_off_requests_public_id", true, "`public_id`", "")
		requests.AddIndex("idx_time_off_requests_company_status", false, "`company`, `status`", "")
		requests.AddIndex("idx_time_off_requests_company_dates", false, "`company`, `start_date`, `end_date`", "")
		if err := app.Save(requests); err != nil {
			return err
		}

		entries, err := app.FindCollectionByNameOrId("time_entries")
		if err != nil {
			return err
		}
		entries.Fields.Add(singleRelation("time_off_request", requests.Id, false))
		return app.Save(entries)
	}, func(app core.App) error {
		entries, err := app.FindCollectionByNameOrId("time_entries")
		if err != nil {
			return err
		}
		entries.Fields.RemoveByName("time_off_request")
		if err := app.Save(entries); err != nil {
			return err
		}
		requests, err := app.FindCollectionByNameOrId("time_off_requests")
		if err != nil {
			return err
		}
		return app.Delete(requests)
	})
}
