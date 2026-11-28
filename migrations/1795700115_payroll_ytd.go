package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

var payrollYTDFields = []string{
	"pensionable_cents", "insurable_cents", "qpip_insurable_cents",
	"cpp_cents", "cpp2_cents", "qpp_cents", "qpp2_cents", "ei_cents", "qpip_cents",
}

var payrollSnapshotFields = []string{
	"pensionable_cents", "insurable_cents", "qpip_insurable_cents", "vacation_accrued_cents",
}

func init() {
	m.Register(func(app core.App) error {
		profiles, err := app.FindCollectionByNameOrId("employee_payroll_profiles")
		if err != nil {
			return err
		}
		for _, name := range []string{"opening_balances_as_of", "date_of_birth", "cpt30_election_date"} {
			profiles.Fields.Add(&core.TextField{Name: name, Max: 10, Pattern: isoDatePattern})
		}
		for _, name := range payrollYTDFields {
			profiles.Fields.Add(centsField("opening_"+name, false))
		}
		profiles.Fields.Add(
			&core.BoolField{Name: "accrue_vacation"},
			&core.BoolField{Name: "income_tax_exempt"},
			&core.BoolField{Name: "federal_claim_zero"},
			&core.BoolField{Name: "provincial_claim_zero"},
			centsField("annual_tax_deductions_cents", false),
			centsField("additional_tax_cents", false),
		)
		if err := app.Save(profiles); err != nil {
			return err
		}
		items, err := app.FindCollectionByNameOrId("pay_run_items")
		if err != nil {
			return err
		}
		for _, name := range payrollSnapshotFields {
			items.Fields.Add(centsField(name, false))
		}
		items.Fields.Add(centsField("additional_tax_cents", false), &core.TextField{Name: "ytd_basis_hash", Max: 64})
		return app.Save(items)
	}, func(app core.App) error {
		items, err := app.FindCollectionByNameOrId("pay_run_items")
		if err != nil {
			return err
		}
		for _, name := range append([]string{"ytd_basis_hash", "additional_tax_cents"}, payrollSnapshotFields...) {
			items.Fields.RemoveByName(name)
		}
		if err := app.Save(items); err != nil {
			return err
		}
		profiles, err := app.FindCollectionByNameOrId("employee_payroll_profiles")
		if err != nil {
			return err
		}
		for _, name := range []string{"opening_balances_as_of", "date_of_birth", "cpt30_election_date", "accrue_vacation", "income_tax_exempt", "federal_claim_zero", "provincial_claim_zero", "annual_tax_deductions_cents", "additional_tax_cents"} {
			profiles.Fields.RemoveByName(name)
		}
		for _, name := range payrollYTDFields {
			profiles.Fields.RemoveByName("opening_" + name)
		}
		return app.Save(profiles)
	})
}
