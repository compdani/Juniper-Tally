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
		accounts, err := app.FindCollectionByNameOrId("accounts")
		if err != nil {
			return err
		}
		journals, err := app.FindCollectionByNameOrId("journal_entries")
		if err != nil {
			return err
		}
		remittances := core.NewBaseCollection("payroll_remittances")
		remittances.Fields.Add(publicIDField(),
			singleRelation("company", companies.Id, true),
			singleRelation("bank_account", accounts.Id, true),
			singleRelation("journal_entry", journals.Id, false),
			&core.SelectField{Name: "agency", Values: []string{"cra", "revenu_quebec", "workers_comp"}, Required: true},
			&core.SelectField{Name: "status", Values: []string{"paid", "voided"}, Required: true},
			&core.TextField{Name: "frequency", Max: 24},
			&core.TextField{Name: "reference", Max: 255},
			&core.TextField{Name: "notes", Max: longTextMax},
			&core.JSONField{Name: "breakdown"},
			centsField("total_cents", false),
			&core.DateField{Name: "posted_at"},
			&core.DateField{Name: "voided_at"},
		)
		for _, name := range []string{"period_start", "period_end", "due_date", "payment_date"} {
			remittances.Fields.Add(&core.TextField{Name: name, Required: true, Max: 10, Pattern: isoDatePattern})
		}
		remittances.AddIndex("idx_payroll_remittances_public_id", true, "public_id", "")
		remittances.AddIndex("idx_payroll_remittances_paid_period", true, "company, agency, period_start", "status = 'paid'")
		if err := app.Save(remittances); err != nil {
			return err
		}
		wc := core.NewBaseCollection("workers_comp_settings")
		wc.Fields.Add(
			singleRelation("company", companies.Id, true),
			&core.SelectField{Name: "province", Values: canadianProvinces, Required: true},
			&core.NumberField{Name: "rate_bp", OnlyInt: true},
			optionalAccrualAmount("annual_max_assessable_cents"),
			&core.BoolField{Name: "is_active"},
		)
		wc.AddIndex("idx_workers_comp_company_province", true, "company, province", "")
		if err := app.Save(wc); err != nil {
			return err
		}
		return updatePayrollRemittanceFields(app, true)
	}, func(app core.App) error {
		for _, name := range []string{"payroll_remittances", "workers_comp_settings"} {
			col, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			if err := app.Delete(col); err != nil {
				return err
			}
		}
		return updatePayrollRemittanceFields(app, false)
	})
}

func updatePayrollRemittanceFields(app core.App, add bool) error {
	for _, entry := range []struct {
		collection string
		fields     []core.Field
	}{
		{"companies", []core.Field{
			&core.SelectField{Name: "payroll_remittance_frequency", Values: []string{"quarterly", "monthly", "accelerated_1", "accelerated_2"}},
			&core.NumberField{Name: "qhsf_rate_bp", OnlyInt: true},
			&core.NumberField{Name: "cnesst_rate_bp", OnlyInt: true},
		}},
		{"employee_payroll_profiles", []core.Field{
			&core.BoolField{Name: "workers_comp_exempt"},
			optionalAccrualAmount("workers_comp_rate_bp"),
		}},
		{"pay_run_items", []core.Field{
			centsField("employer_cnesst_cents", false),
			centsField("employer_wc_cents", false),
		}},
	} {
		col, err := app.FindCollectionByNameOrId(entry.collection)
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
	return nil
}
