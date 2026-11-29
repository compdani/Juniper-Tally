package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// payrollTimeEditLockResources appends the two payroll records Laravel lists in
// App\Support\EditLocks\EditLockables (PayrollSchedule and TimeOffPolicy) to the
// staff lease allowlist. Time entries and time-off requests are deliberately
// not lockable, matching Laravel.
var payrollTimeEditLockResources = []string{"payroll_schedules", "time_off_policies"}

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
		items, err := app.FindCollectionByNameOrId("items")
		if err != nil {
			return err
		}
		invoices, err := app.FindCollectionByNameOrId("invoices")
		if err != nil {
			return err
		}
		classifications, err := app.FindCollectionByNameOrId("classifications")
		if err != nil {
			return err
		}
		locations, err := app.FindCollectionByNameOrId("locations")
		if err != nil {
			return err
		}
		payRuns, err := app.FindCollectionByNameOrId("pay_runs")
		if err != nil {
			return err
		}
		policies, err := app.FindCollectionByNameOrId("time_off_policies")
		if err != nil {
			return err
		}

		// Laravel's payroll_overtime_weekly_threshold_hours is a nullable
		// decimal; text preserves "unset" separately from a configured zero.
		companies.Fields.Add(&core.TextField{Name: "payroll_overtime_weekly_threshold_hours", Max: 32, Pattern: decimalQuantityPattern})
		if err := app.Save(companies); err != nil {
			return err
		}

		// App\Enums\PayFrequency values and the category list in
		// database/migrations/2026_06_09_130000_create_time_off_policy_tables.php.
		policies.Fields.Add(
			publicIDField(),
			&core.SelectField{Name: "category", Values: []string{"vacation", "sick", "personal", "bereavement", "other", "unpaid"}, MaxSelect: 1},
			&core.BoolField{Name: "is_default"},
		)
		if err := app.Save(policies); err != nil {
			return err
		}
		// Existing checkpoints may already hold policies without a public id.
		// Number them before the unique index is added, then advance the shared
		// sequence so a later save cannot reuse one.
		existing, err := app.FindRecordsByFilter("time_off_policies", "", "id", 0, 0)
		if err != nil {
			return err
		}
		nextPublicID := int64(1)
		for _, rec := range existing {
			if rec.GetInt64("public_id") == 0 {
				rec.Set("public_id", nextPublicID)
				if err := app.Save(rec); err != nil {
					return err
				}
			}
			nextPublicID = max(nextPublicID, rec.GetInt64("public_id")+1)
		}
		policies.AddIndex("idx_time_off_policies_public_id", true, "`public_id`", "")
		if err := app.Save(policies); err != nil {
			return err
		}
		if len(existing) > 0 {
			sequences, err := app.FindCollectionByNameOrId("ll_sequences")
			if err != nil {
				return err
			}
			sequence, err := app.FindFirstRecordByFilter("ll_sequences", "scope = {:scope}", dbx.Params{"scope": "time_off_policies.public_id"})
			if err != nil {
				sequence = core.NewRecord(sequences)
				sequence.Set("scope", "time_off_policies.public_id")
				sequence.Set("value", nextPublicID)
			} else if sequence.GetInt64("value") < nextPublicID {
				sequence.Set("value", nextPublicID)
			}
			if err := app.Save(sequence); err != nil {
				return err
			}
		}

		schedules := core.NewBaseCollection("payroll_schedules")
		schedules.Fields.Add(
			publicIDField(),
			singleRelation("company", companies.Id, true),
			&core.TextField{Name: "name", Required: true, Max: 255},
			&core.SelectField{Name: "frequency", Required: true, MaxSelect: 1, Values: payFrequencies},
			&core.NumberField{Name: "periods_per_year", Required: true, OnlyInt: true, Min: numberLimit(0), Max: numberLimit(100)},
			&core.TextField{Name: "anchor_period_end_date", Required: true, Max: 10, Pattern: isoDatePattern},
			&core.NumberField{Name: "default_pay_offset_days", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(60)},
			&core.BoolField{Name: "is_active"},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		schedules.AddIndex("idx_payroll_schedules_public_id", true, "`public_id`", "")
		schedules.AddIndex("idx_payroll_schedules_company_active", false, "`company`, `is_active`", "")
		if err := app.Save(schedules); err != nil {
			return err
		}

		// database/migrations/2026_06_05_050000_create_pay_runs_table.php and
		// 2026_06_05_040002_create_employee_payroll_profiles_table.php both link
		// a schedule; the port already carries the frequency itself, so the
		// relation is optional provenance for the schedule-derived period.
		payRuns.Fields.Add(singleRelation("payroll_schedule", schedules.Id, false))
		if err := app.Save(payRuns); err != nil {
			return err
		}

		entries := core.NewBaseCollection("time_entries")
		entries.Fields.Add(
			publicIDField(),
			singleRelation("company", companies.Id, true),
			singleRelation("contact", contacts.Id, true),
			&core.TextField{Name: "date_worked", Required: true, Max: 10, Pattern: isoDatePattern},
			&core.TextField{Name: "hours", Max: 32, Pattern: decimalQuantityPattern},
			&core.TextField{Name: "pay_code", Required: true, Max: 40},
			&core.TextField{Name: "description", Max: longTextMax},
			&core.BoolField{Name: "billable"},
			singleRelation("customer", contacts.Id, false),
			singleRelation("item", items.Id, false),
			optionalAccrualAmount("billable_rate_cents"),
			singleRelation("class", classifications.Id, false),
			singleRelation("location", locations.Id, false),
			&core.SelectField{Name: "status", Required: true, MaxSelect: 1, Values: []string{"pending", "approved", "rejected"}},
			singleRelation("pay_run", payRuns.Id, false),
			singleRelation("invoice", invoices.Id, false),
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		entries.AddIndex("idx_time_entries_public_id", true, "`public_id`", "")
		entries.AddIndex("idx_time_entries_company_contact_date", false, "`company`, `contact`, `date_worked`", "")
		entries.AddIndex("idx_time_entries_company_customer_status", false, "`company`, `customer`, `status`", "")
		entries.AddIndex("idx_time_entries_company_pay_run", false, "`company`, `pay_run`", "")
		entries.AddIndex("idx_time_entries_company_invoice", false, "`company`, `invoice`", "")
		if err := app.Save(entries); err != nil {
			return err
		}

		current, err := editLockResourceValues(app)
		if err != nil {
			return err
		}
		return setEditLockResources(app, append(slices.Clone(current), payrollTimeEditLockResources...))
	}, func(app core.App) error {
		for _, resource := range payrollTimeEditLockResources {
			if err := deleteEditLocksForResource(app, resource); err != nil {
				return err
			}
		}
		current, err := editLockResourceValues(app)
		if err != nil {
			return err
		}
		if err := setEditLockResources(app, slices.DeleteFunc(slices.Clone(current), func(value string) bool {
			return slices.Contains(payrollTimeEditLockResources, value)
		})); err != nil {
			return err
		}

		entries, err := app.FindCollectionByNameOrId("time_entries")
		if err != nil {
			return err
		}
		if err := app.Delete(entries); err != nil {
			return err
		}
		payRuns, err := app.FindCollectionByNameOrId("pay_runs")
		if err != nil {
			return err
		}
		payRuns.Fields.RemoveByName("payroll_schedule")
		if err := app.Save(payRuns); err != nil {
			return err
		}
		schedules, err := app.FindCollectionByNameOrId("payroll_schedules")
		if err != nil {
			return err
		}
		if err := app.Delete(schedules); err != nil {
			return err
		}
		policies, err := app.FindCollectionByNameOrId("time_off_policies")
		if err != nil {
			return err
		}
		policies.RemoveIndex("idx_time_off_policies_public_id")
		policies.Fields.RemoveByName("public_id")
		policies.Fields.RemoveByName("category")
		policies.Fields.RemoveByName("is_default")
		if err := app.Save(policies); err != nil {
			return err
		}
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		companies.Fields.RemoveByName("payroll_overtime_weekly_threshold_hours")
		return app.Save(companies)
	})
}
