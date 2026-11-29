package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

// 1795702050 adds the generic pay-amount columns Laravel's employee payroll
// form edits (database/migrations/2026_06_05_040002_create_employee_payroll_profiles_table.php):
// annual salary and hourly rate are separate amounts (only the one matching
// pay_basis is stored) and default_hours_per_period is the form's optional
// decimal. rate_cents stays the active rate the pay-run engine reads; the
// service keeps it in step with the column the pay basis selects.
func init() {
	m.Register(func(app core.App) error {
		profiles, err := app.FindCollectionByNameOrId("employee_payroll_profiles")
		if err != nil {
			return err
		}
		profiles.Fields.Add(
			centsField("annual_salary_cents", false),
			centsField("hourly_rate_cents", false),
			&core.TextField{Name: "default_hours_per_period", Max: 32, Pattern: decimalQuantityPattern},
		)
		// Laravel allows a 100% vacation rate; the original field capped at 25%.
		if vacation, ok := profiles.Fields.GetByName("vacation_rate_bps").(*core.NumberField); ok {
			vacation.Max = types.Pointer(10000.0)
		}
		if err := app.Save(profiles); err != nil {
			return err
		}
		// Existing profiles carry one active rate; seed the column its pay type
		// reads so a reopened form shows the amount it has been paying.
		if _, err := app.DB().NewQuery(
			"UPDATE employee_payroll_profiles SET annual_salary_cents = rate_cents WHERE pay_type = 'salary' AND (annual_salary_cents IS NULL OR annual_salary_cents = 0)",
		).Execute(); err != nil {
			return err
		}
		_, err = app.DB().NewQuery(
			"UPDATE employee_payroll_profiles SET hourly_rate_cents = rate_cents WHERE pay_type IN ('hourly', 'commission') AND (hourly_rate_cents IS NULL OR hourly_rate_cents = 0)",
		).Execute()
		return err
	}, func(app core.App) error {
		profiles, err := app.FindCollectionByNameOrId("employee_payroll_profiles")
		if err != nil {
			return err
		}
		if vacation, ok := profiles.Fields.GetByName("vacation_rate_bps").(*core.NumberField); ok {
			vacation.Max = types.Pointer(2500.0)
		}
		for _, name := range []string{"annual_salary_cents", "hourly_rate_cents", "default_hours_per_period"} {
			profiles.Fields.RemoveByName(name)
		}
		return app.Save(profiles)
	})
}
