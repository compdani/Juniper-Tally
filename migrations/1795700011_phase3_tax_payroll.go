package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

var (
	taxReturnStatuses = []string{
		"draft",
		"prepared",
		"filed",
		"voided",
	}

	payFrequencies = []string{
		"weekly",
		"biweekly",
		"semi_monthly",
		"monthly",
	}

	payTypes = []string{
		"salary",
		"hourly",
	}

	payRunStatuses = []string{
		"draft",
		"calculated",
		"posted",
		"voided",
	}

	canadianProvinces = []string{
		"AB", "BC", "MB", "NB", "NL", "NS", "NT", "NU", "ON", "PE", "QC", "SK", "YT",
	}
)

func init() {
	m.Register(func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return fmt.Errorf("find companies collection: %w", err)
		}
		users, err := txApp.FindCollectionByNameOrId("users")
		if err != nil {
			return fmt.Errorf("find users collection: %w", err)
		}
		accounts, err := txApp.FindCollectionByNameOrId("accounts")
		if err != nil {
			return fmt.Errorf("find accounts collection: %w", err)
		}
		contacts, err := txApp.FindCollectionByNameOrId("contacts")
		if err != nil {
			return fmt.Errorf("find contacts collection: %w", err)
		}
		journals, err := txApp.FindCollectionByNameOrId("journal_entries")
		if err != nil {
			return fmt.Errorf("find journal_entries collection: %w", err)
		}

		// Extend asset_categories with optional cca_class and add cca_pools for T2125 Area A CCA schedules.
		assetCategories, err := txApp.FindCollectionByNameOrId("asset_categories")
		if err != nil {
			return fmt.Errorf("find asset_categories collection: %w", err)
		}
		assetCategories.Fields.Add(&core.TextField{Name: "cca_class", Max: 32})
		if err := txApp.Save(assetCategories); err != nil {
			return fmt.Errorf("add cca_class to asset_categories: %w", err)
		}

		ccaPools := core.NewBaseCollection("cca_pools")
		ccaPools.Fields.Add(
			publicIDField(),
			singleRelation("company", companies.Id, true),
			&core.NumberField{Name: "tax_year", OnlyInt: true, Required: true, Min: types.Pointer(2000.0), Max: types.Pointer(2100.0)},
			&core.TextField{Name: "cca_class", Required: true, Max: 32},
			centsField("opening_ucc_cents", false),
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		ccaPools.AddIndex("idx_cca_pools_public_id", true, "`public_id`", "")
		ccaPools.AddIndex("idx_cca_pools_company_year_class", true, "`company`, `tax_year`, `cca_class`", "")
		if err := txApp.Save(ccaPools); err != nil {
			return fmt.Errorf("create cca_pools collection: %w", err)
		}

		// Tax Agencies, Tax Codes, Tax Returns
		taxAgencies := core.NewBaseCollection("tax_agencies")
		taxAgencies.Fields.Add(
			publicIDField(),
			singleRelation("company", companies.Id, true),
			&core.TextField{Name: "name", Required: true, Max: 255},
			&core.TextField{Name: "registration_number", Max: 120},
			singleRelation("liability_account", accounts.Id, true),
			&core.BoolField{Name: "is_active"},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		taxAgencies.AddIndex("idx_tax_agencies_public_id", true, "`public_id`", "")
		taxAgencies.AddIndex("idx_tax_agencies_company_name", true, "`company`, `name`", "")
		if err := txApp.Save(taxAgencies); err != nil {
			return fmt.Errorf("create tax_agencies collection: %w", err)
		}

		taxCodes := core.NewBaseCollection("tax_codes")
		taxCodes.Fields.Add(
			publicIDField(),
			singleRelation("company", companies.Id, true),
			singleRelation("tax_agency", taxAgencies.Id, true),
			&core.TextField{Name: "code", Required: true, Max: 40},
			&core.TextField{Name: "name", Required: true, Max: 255},
			&core.TextField{Name: "rate", Required: true, Max: 32, Pattern: decimalQuantityPattern},
			&core.BoolField{Name: "is_recoverable"},
			&core.BoolField{Name: "is_active"},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		taxCodes.AddIndex("idx_tax_codes_public_id", true, "`public_id`", "")
		taxCodes.AddIndex("idx_tax_codes_company_code", true, "`company`, `code`", "")
		if err := txApp.Save(taxCodes); err != nil {
			return fmt.Errorf("create tax_codes collection: %w", err)
		}

		taxReturns := core.NewBaseCollection("tax_returns")
		taxReturns.Fields.Add(
			publicIDField(),
			singleRelation("company", companies.Id, true),
			singleRelation("tax_agency", taxAgencies.Id, true),
			&core.TextField{Name: "period_start", Required: true, Max: 10, Pattern: isoDatePattern},
			&core.TextField{Name: "period_end", Required: true, Max: 10, Pattern: isoDatePattern},
			&core.SelectField{Name: "status", Values: taxReturnStatuses, Required: true, MaxSelect: 1},
			centsField("sales_tax_cents", true),
			centsField("input_tax_cents", true),
			centsField("adjustments_cents", true),
			centsField("net_tax_cents", true),
			&core.TextField{Name: "notes", Max: longTextMax},
			singleRelation("journal_entry", journals.Id, false),
			&core.DateField{Name: "filed_at"},
			singleRelation("filed_by_user", users.Id, false),
			&core.DateField{Name: "deleted_at"},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		taxReturns.AddIndex("idx_tax_returns_public_id", true, "`public_id`", "")
		taxReturns.AddIndex("idx_tax_returns_agency_period", false, "`company`, `tax_agency`, `period_start`, `period_end`", "")
		if err := txApp.Save(taxReturns); err != nil {
			return fmt.Errorf("create tax_returns collection: %w", err)
		}

		// Payroll: employee_payroll_profiles, pay_runs, pay_run_items
		profiles := core.NewBaseCollection("employee_payroll_profiles")
		profiles.Fields.Add(
			publicIDField(),
			singleRelation("company", companies.Id, true),
			singleRelation("contact", contacts.Id, true),
			&core.SelectField{Name: "province", Values: canadianProvinces, Required: true, MaxSelect: 1},
			&core.SelectField{Name: "pay_frequency", Values: payFrequencies, Required: true, MaxSelect: 1},
			&core.SelectField{Name: "pay_type", Values: payTypes, Required: true, MaxSelect: 1},
			centsField("rate_cents", false),
			centsField("federal_td1_cents", false),
			centsField("provincial_td1_cents", false),
			&core.NumberField{Name: "vacation_rate_bps", OnlyInt: true, Min: types.Pointer(0.0), Max: types.Pointer(2500.0)},
			&core.BoolField{Name: "cpp_exempt"},
			&core.BoolField{Name: "ei_exempt"},
			&core.BoolField{Name: "qpip_exempt"},
			&core.TextField{Name: "sin_encrypted", Max: 512},
			&core.BoolField{Name: "is_active"},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		profiles.AddIndex("idx_emp_payroll_profiles_public_id", true, "`public_id`", "")
		profiles.AddIndex("idx_emp_payroll_profiles_company_contact", true, "`company`, `contact`", "")
		if err := txApp.Save(profiles); err != nil {
			return fmt.Errorf("create employee_payroll_profiles collection: %w", err)
		}

		payRuns := core.NewBaseCollection("pay_runs")
		payRuns.Fields.Add(
			publicIDField(),
			singleRelation("company", companies.Id, true),
			&core.TextField{Name: "pay_run_no", Required: true, Max: 80},
			&core.SelectField{Name: "pay_frequency", Values: payFrequencies, Required: true, MaxSelect: 1},
			&core.TextField{Name: "period_start", Required: true, Max: 10, Pattern: isoDatePattern},
			&core.TextField{Name: "period_end", Required: true, Max: 10, Pattern: isoDatePattern},
			&core.TextField{Name: "pay_date", Required: true, Max: 10, Pattern: isoDatePattern},
			&core.SelectField{Name: "status", Values: payRunStatuses, Required: true, MaxSelect: 1},
			centsField("gross_cents", false),
			centsField("employee_deductions_cents", false),
			centsField("net_cents", false),
			centsField("employer_contributions_cents", false),
			singleRelation("journal_entry", journals.Id, false),
			&core.DateField{Name: "posted_at"},
			singleRelation("posted_by_user", users.Id, false),
			&core.DateField{Name: "voided_at"},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		payRuns.AddIndex("idx_pay_runs_public_id", true, "`public_id`", "")
		payRuns.AddIndex("idx_pay_runs_company_no", true, "`company`, `pay_run_no`", "")
		if err := txApp.Save(payRuns); err != nil {
			return fmt.Errorf("create pay_runs collection: %w", err)
		}

		payRunItems := core.NewBaseCollection("pay_run_items")
		payRunItems.Fields.Add(
			publicIDField(),
			singleRelation("company", companies.Id, true),
			singleRelation("pay_run", payRuns.Id, true),
			singleRelation("contact", contacts.Id, true),
			&core.SelectField{Name: "province", Values: canadianProvinces, Required: true, MaxSelect: 1},
			&core.TextField{Name: "hours", Max: 32, Pattern: decimalQuantityPattern},
			centsField("regular_pay_cents", false),
			centsField("vacation_pay_cents", false),
			centsField("gross_cents", false),
			centsField("cpp_cents", false),
			centsField("cpp2_cents", false),
			centsField("qpp_cents", false),
			centsField("qpp2_cents", false),
			centsField("ei_cents", false),
			centsField("qpip_cents", false),
			centsField("federal_tax_cents", false),
			centsField("provincial_tax_cents", false),
			centsField("quebec_tax_cents", false),
			centsField("net_pay_cents", false),
			centsField("employer_cpp_cents", false),
			centsField("employer_cpp2_cents", false),
			centsField("employer_qpp_cents", false),
			centsField("employer_qpp2_cents", false),
			centsField("employer_ei_cents", false),
			centsField("employer_qpip_cents", false),
			centsField("employer_qhsf_cents", false),
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		payRunItems.AddIndex("idx_pay_run_items_public_id", true, "`public_id`", "")
		payRunItems.AddIndex("idx_pay_run_items_run_contact", true, "`pay_run`, `contact`", "")
		if err := txApp.Save(payRunItems); err != nil {
			return fmt.Errorf("create pay_run_items collection: %w", err)
		}

		return nil
	}, func(txApp core.App) error {
		for _, name := range []string{
			"pay_run_items",
			"pay_runs",
			"employee_payroll_profiles",
			"tax_returns",
			"tax_codes",
			"tax_agencies",
			"cca_pools",
		} {
			if col, err := txApp.FindCollectionByNameOrId(name); err == nil && col != nil {
				if err := txApp.Delete(col); err != nil {
					return fmt.Errorf("delete %s collection: %w", name, err)
				}
			}
		}
		if ac, err := txApp.FindCollectionByNameOrId("asset_categories"); err == nil && ac != nil {
			ac.Fields.RemoveByName("cca_class")
			if err := txApp.Save(ac); err != nil {
				return fmt.Errorf("remove cca_class from asset_categories: %w", err)
			}
		}
		return nil
	})
}
