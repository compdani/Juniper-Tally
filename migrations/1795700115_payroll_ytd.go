package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

var payrollYTDFields = []string{
	"gross_cents", "tax_withheld_cents", "employee_deductions_cents", "net_pay_cents", "employer_contributions_cents",
}

func init() {
	m.Register(func(app core.App) error {
		profiles, err := app.FindCollectionByNameOrId("employee_payroll_profiles")
		if err != nil {
			return err
		}
		for _, name := range []string{"opening_balances_as_of", "date_of_birth"} {
			profiles.Fields.Add(&core.TextField{Name: name, Max: 10, Pattern: isoDatePattern})
		}
		for _, name := range payrollYTDFields {
			profiles.Fields.Add(centsField("opening_"+name, false))
		}
		profiles.Fields.Add(&core.BoolField{Name: "accrue_vacation"})
		if err := app.Save(profiles); err != nil {
			return err
		}
		items, err := app.FindCollectionByNameOrId("pay_run_items")
		if err != nil {
			return err
		}
		items.Fields.Add(centsField("vacation_accrued_cents", false), &core.TextField{Name: "ytd_basis_hash", Max: 64})
		return app.Save(items)
	}, func(app core.App) error {
		items, err := app.FindCollectionByNameOrId("pay_run_items")
		if err != nil {
			return err
		}
		for _, name := range []string{"ytd_basis_hash", "vacation_accrued_cents"} {
			items.Fields.RemoveByName(name)
		}
		if err := app.Save(items); err != nil {
			return err
		}
		profiles, err := app.FindCollectionByNameOrId("employee_payroll_profiles")
		if err != nil {
			return err
		}
		for _, name := range []string{"opening_balances_as_of", "date_of_birth", "accrue_vacation"} {
			profiles.Fields.RemoveByName(name)
		}
		for _, name := range payrollYTDFields {
			profiles.Fields.RemoveByName("opening_" + name)
		}
		return app.Save(profiles)
	})
}
