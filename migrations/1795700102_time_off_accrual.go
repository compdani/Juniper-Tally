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
		profiles, err := app.FindCollectionByNameOrId("employee_payroll_profiles")
		if err != nil {
			return err
		}
		profiles.Fields.Add(&core.TextField{Name: "hire_date", Max: 10, Pattern: isoDatePattern})
		if err := app.Save(profiles); err != nil {
			return err
		}

		policies := core.NewBaseCollection("time_off_policies")
		policies.Fields.Add(
			singleRelation("company", companies.Id, true),
			&core.TextField{Name: "name", Max: 255, Required: true},
			&core.TextField{Name: "code", Max: 40, Required: true},
			&core.SelectField{Name: "unit", Required: true, Values: []string{"hours", "dollars"}},
			&core.SelectField{Name: "accrual_method", Required: true, Values: []string{"manual", "beginning_of_year", "anniversary", "per_pay_period", "per_hour_worked"}},
			centsField("rate_hundredths", false),
			optionalAccrualAmount("annual_cap_hundredths"),
			optionalAccrualAmount("carryover_max_hundredths"),
			optionalAccrualAmount("carryover_max_cents"),
			&core.BoolField{Name: "is_active"},
		)
		policies.AddIndex("idx_time_off_policy_company_code", true, "company, code", "")
		if err := app.Save(policies); err != nil {
			return err
		}

		assignments := core.NewBaseCollection("employee_time_off_policies")
		assignments.Fields.Add(
			singleRelation("company", companies.Id, true),
			singleRelation("profile", profiles.Id, true),
			singleRelation("policy", policies.Id, true),
			centsField("opening_balance_hundredths", false),
			optionalAccrualAmount("rate_override_hundredths"),
			&core.TextField{Name: "last_accrued_on", Max: 10, Pattern: isoDatePattern},
			&core.BoolField{Name: "is_active"},
		)
		assignments.AddIndex("idx_time_off_assignment_profile_policy", true, "profile, policy", "")
		assignments.AddIndex("idx_time_off_assignment_company", false, "company, is_active", "")
		if err := app.Save(assignments); err != nil {
			return err
		}

		balances := core.NewBaseCollection("employee_accrual_balances")
		balances.Fields.Add(
			singleRelation("company", companies.Id, true),
			singleRelation("profile", profiles.Id, true),
			&core.TextField{Name: "code", Max: 40, Required: true},
			&core.TextField{Name: "name", Max: 255, Required: true},
			centsField("balance_hundredths", true),
			centsField("accrued_ytd_hundredths", true),
			centsField("used_ytd_hundredths", true),
			centsField("balance_cents", true),
			centsField("accrued_ytd_cents", true),
			centsField("used_ytd_cents", true),
		)
		balances.AddIndex("idx_accrual_balance_profile_code", true, "profile, code", "")
		return app.Save(balances)
	}, func(app core.App) error {
		for _, name := range []string{"employee_accrual_balances", "employee_time_off_policies", "time_off_policies"} {
			col, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			if err := app.Delete(col); err != nil {
				return err
			}
		}
		col, err := app.FindCollectionByNameOrId("employee_payroll_profiles")
		if err != nil {
			return err
		}
		col.Fields.RemoveByName("hire_date")
		return app.Save(col)
	})
}

// PocketBase numbers default to zero. Text preserves the distinction between
// no cap or override and a configured zero.
func optionalAccrualAmount(name string) *core.TextField {
	return &core.TextField{Name: name, Max: 16, Pattern: "^[0-9]{1,16}$"}
}
