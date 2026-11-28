package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		if err := updatePayrollSlipFields(app, true); err != nil {
			return err
		}
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		contacts, err := app.FindCollectionByNameOrId("contacts")
		if err != nil {
			return err
		}
		filings := core.NewBaseCollection("payroll_slip_filings")
		filings.Fields.Add(
			singleRelation("company", companies.Id, true),
			&core.SelectField{Name: "slip_type", Values: []string{"t4", "rl1"}, Required: true},
			&core.NumberField{Name: "year", OnlyInt: true, Required: true},
			&core.DateField{Name: "finalized_at", Required: true},
			&core.JSONField{Name: "summary"},
		)
		filings.AddIndex("idx_payroll_slip_filings_company_type_year", true, "company, slip_type, year", "")
		if err := app.Save(filings); err != nil {
			return err
		}
		lines := core.NewBaseCollection("payroll_slip_filing_lines")
		filing := singleRelation("filing", filings.Id, true)
		filing.CascadeDelete = true
		lines.Fields.Add(singleRelation("company", companies.Id, true), singleRelation("contact", contacts.Id, true), filing,
			&core.JSONField{Name: "data", Required: true},
		)
		lines.AddIndex("idx_payroll_slip_filing_lines_filing_contact", true, "filing, contact", "")
		return app.Save(lines)
	}, func(app core.App) error {
		for _, name := range []string{"payroll_slip_filing_lines", "payroll_slip_filings"} {
			col, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			if err := app.Delete(col); err != nil {
				return err
			}
		}
		return updatePayrollSlipFields(app, false)
	})
}

func updatePayrollSlipFields(app core.App, add bool) error {
	for _, entry := range []struct {
		collection string
		fields     []core.Field
	}{
		{"companies", []core.Field{
			&core.TextField{Name: "payroll_business_number", Max: 30},
			&core.TextField{Name: "payroll_rp_account", Max: 30},
			&core.TextField{Name: "payroll_rq_identification_number", Max: 24},
			&core.TextField{Name: "payroll_rq_file_number", Max: 24},
			&core.TextField{Name: "payroll_contact_name", Max: 100},
			&core.TextField{Name: "payroll_contact_email", Max: 60},
			&core.TextField{Name: "payroll_contact_phone", Max: 50},
			&core.TextField{Name: "payroll_cra_rep_id", Max: 7},
			&core.TextField{Name: "payroll_legal_name", Max: 255},
			&core.TextField{Name: "payroll_address_line1", Max: 255},
			&core.TextField{Name: "payroll_address_line2", Max: 255},
			&core.TextField{Name: "payroll_address_city", Max: 120},
			&core.TextField{Name: "payroll_address_postal_code", Max: 40},
			&core.NumberField{Name: "payroll_dental_benefits_code", OnlyInt: true},
			&core.BoolField{Name: "wsdrf_applicable"},
		}},
		{"employee_payroll_profiles", []core.Field{
			&core.TextField{Name: "employee_id", Max: 80},
			&core.TextField{Name: "job_title", Max: 120},
			&core.TextField{Name: "document_locale", Max: 8},
			&core.NumberField{Name: "dental_benefits_code", OnlyInt: true},
			&core.NumberField{Name: "default_hours_per_period"},
			&core.BoolField{Name: "indian_act_exempt"},
		}},
		{"pay_run_items", []core.Field{
			&core.BoolField{Name: "indian_act_exempt"},
			centsField("roe_insurable_earnings_cents", false),
			&core.NumberField{Name: "insurable_hours"},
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
