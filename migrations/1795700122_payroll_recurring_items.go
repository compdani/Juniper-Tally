package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		profiles, err := app.FindCollectionByNameOrId("employee_payroll_profiles")
		if err != nil {
			return err
		}
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		col := core.NewBaseCollection("employee_recurring_items")
		profile := singleRelation("profile", profiles.Id, true)
		profile.CascadeDelete = true
		col.Fields.Add(singleRelation("company", companies.Id, true), profile,
			&core.TextField{Name: "code", Max: 40, Required: true},
			&core.SelectField{Name: "kind", Values: []string{"earning", "deduction", "contribution", "accrual"}, Required: true},
			&core.JSONField{Name: "data", Required: true}, &core.BoolField{Name: "is_active"},
		)
		col.AddIndex("idx_employee_recurring_profile_code", true, "profile, kind, code", "")
		if err := app.Save(col); err != nil {
			return err
		}
		return payrollRecurringSnapshotFields(app, true)
	}, func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("employee_recurring_items")
		if err != nil {
			return err
		}
		if err := app.Delete(col); err != nil {
			return err
		}
		return payrollRecurringSnapshotFields(app, false)
	})
}

func payrollRecurringSnapshotFields(app core.App, add bool) error {
	col, err := app.FindCollectionByNameOrId("pay_run_items")
	if err != nil {
		return err
	}
	for _, field := range []core.Field{
		&core.JSONField{Name: "recurring_earnings"}, &core.JSONField{Name: "recurring_deductions"},
		&core.JSONField{Name: "recurring_contributions"},
		centsField("voluntary_deductions_cents", false), centsField("taxable_benefit_cents", false),
	} {
		if add {
			col.Fields.Add(field)
		} else {
			col.Fields.RemoveByName(field.GetName())
		}
	}
	return app.Save(col)
}
