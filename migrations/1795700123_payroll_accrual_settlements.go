package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		return updatePayrollTakeFields(app, true)
	}, func(app core.App) error {
		return updatePayrollTakeFields(app, false)
	})
}

func updatePayrollTakeFields(app core.App, add bool) error {
	for _, entry := range []struct {
		collection string
		field      core.Field
	}{
		{"time_off_policies", &core.BoolField{Name: "paid"}},
		{"pay_run_items", &core.JSONField{Name: "accrual_takes"}},
		{"pay_run_items", centsField("effective_hourly_rate_cents", false)},
		{"companies", &core.BoolField{Name: "payroll_banked_overtime_liability"}},
		{"employee_payroll_profiles", &core.BoolField{Name: "banked_overtime_enabled"}},
		{"employee_payroll_profiles", &core.TextField{Name: "banked_overtime_agreement_date", Max: 10, Pattern: isoDatePattern}},
		{"employee_payroll_profiles", optionalAccrualAmount("banked_overtime_multiplier_bp")},
	} {
		col, err := app.FindCollectionByNameOrId(entry.collection)
		if err != nil {
			return err
		}
		if add {
			col.Fields.Add(entry.field)
		} else {
			col.Fields.RemoveByName(entry.field.GetName())
		}
		if err := app.Save(col); err != nil {
			return err
		}
	}
	return nil
}
