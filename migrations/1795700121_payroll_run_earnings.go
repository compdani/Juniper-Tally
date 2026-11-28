package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		return updatePayrollEarningFields(app, true)
	}, func(app core.App) error {
		return updatePayrollEarningFields(app, false)
	})
}

func updatePayrollEarningFields(app core.App, add bool) error {
	for _, entry := range []struct {
		name   string
		fields []core.Field
	}{
		{"pay_run_items", []core.Field{
			&core.JSONField{Name: "manual_earnings"},
			centsField("bonus_taxable_cents", false),
		}},
		{"companies", []core.Field{&core.NumberField{Name: "payroll_standard_annual_hours", OnlyInt: true}}},
	} {
		col, err := app.FindCollectionByNameOrId(entry.name)
		if err != nil {
			return err
		}
		for _, field := range entry.fields {
			if add {
				col.Fields.Add(field)
			} else {
				col.Fields.RemoveByName(field.GetName())
			}
		}
		if err := app.Save(col); err != nil {
			return err
		}
	}
	profiles, err := app.FindCollectionByNameOrId("employee_payroll_profiles")
	if err != nil {
		return err
	}
	field := profiles.Fields.GetByName("pay_type").(*core.SelectField)
	field.Values = payTypes
	if add {
		field.Values = append(append([]string(nil), payTypes...), "commission")
	} else {
		if _, err := app.DB().NewQuery("UPDATE employee_payroll_profiles SET pay_type = 'salary' WHERE pay_type = 'commission'").Execute(); err != nil {
			return err
		}
	}
	return app.Save(profiles)
}
