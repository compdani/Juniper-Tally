package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// 1795701956 restores the generic employee-payroll-profile fields Laravel's
// employee form owns — the default class and location, the pay schedule, the
// wage expense account and the termination date — plus the effective date on
// an employee time-off assignment. The US-only port keeps its existing
// rate/basis storage; these five pointers are what the profile screen was
// missing.
func init() {
	m.Register(func(app core.App) error {
		profiles, err := app.FindCollectionByNameOrId("employee_payroll_profiles")
		if err != nil {
			return err
		}
		accounts, err := app.FindCollectionByNameOrId("accounts")
		if err != nil {
			return err
		}
		classes, err := app.FindCollectionByNameOrId("classifications")
		if err != nil {
			return err
		}
		locations, err := app.FindCollectionByNameOrId("locations")
		if err != nil {
			return err
		}
		schedules, err := app.FindCollectionByNameOrId("payroll_schedules")
		if err != nil {
			return err
		}
		for _, field := range []core.Field{
			singleRelation("class", classes.Id, false),
			singleRelation("location", locations.Id, false),
			singleRelation("payroll_schedule", schedules.Id, false),
			singleRelation("wage_expense_account", accounts.Id, false),
			&core.TextField{Name: "termination_date", Max: 10, Pattern: isoDatePattern},
		} {
			if profiles.Fields.GetByName(field.GetName()) == nil {
				profiles.Fields.Add(field)
			}
		}
		if err := app.Save(profiles); err != nil {
			return err
		}

		assignments, err := app.FindCollectionByNameOrId("employee_time_off_policies")
		if err != nil {
			return err
		}
		if assignments.Fields.GetByName("effective_date") == nil {
			assignments.Fields.Add(&core.TextField{Name: "effective_date", Max: 10, Pattern: isoDatePattern})
			if err := app.Save(assignments); err != nil {
				return err
			}
		}
		return nil
	}, func(app core.App) error {
		profiles, err := app.FindCollectionByNameOrId("employee_payroll_profiles")
		if err != nil {
			return err
		}
		for _, name := range []string{"class", "location", "payroll_schedule", "wage_expense_account", "termination_date"} {
			profiles.Fields.RemoveByName(name)
		}
		if err := app.Save(profiles); err != nil {
			return err
		}
		if assignments, err := app.FindCollectionByNameOrId("employee_time_off_policies"); err == nil {
			assignments.Fields.RemoveByName("effective_date")
			if err := app.Save(assignments); err != nil {
				return err
			}
		}
		return nil
	})
}
