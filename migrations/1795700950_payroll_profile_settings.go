package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// 1795700950 adds the generic payroll settings columns Laravel's
// settings/payroll screen edits (database/migrations/2026_06_08_180000 and
// 2026_06_11_121300), the designated time-off approver
// (2026_06_11_121200_create_time_off_requests_table.php), and a lookup index
// for the per-record audit history panel.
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
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}

		// US-generic only: the CRA/Revenu Québec identifiers, dental code,
		// remittance frequency, federal-regulation flag and workers'
		// compensation rates stay out with the Canadian payroll scope.
		companies.Fields.Add(
			&core.BoolField{Name: "portal_team_calendar"},
			&core.TextField{Name: "payroll_contact_name", Max: 255},
			&core.TextField{Name: "payroll_contact_email", Max: 255},
			&core.TextField{Name: "payroll_contact_phone", Max: 50},
			&core.TextField{Name: "payroll_work_location", Max: 500},
		)
		if err := app.Save(companies); err != nil {
			return err
		}
		// Laravel's 2026_06_11_121300 migration defaults the team calendar to on.
		if _, err := app.DB().NewQuery("UPDATE companies SET portal_team_calendar = 1 WHERE portal_team_calendar IS NULL OR portal_team_calendar = 0").Execute(); err != nil {
			return err
		}

		profiles.Fields.Add(singleRelation("approver", users.Id, false))
		if err := app.Save(profiles); err != nil {
			return err
		}

		auditRows, err := app.FindCollectionByNameOrId("ll_audit_rows")
		if err != nil {
			return err
		}
		auditRows.AddIndex("idx_ll_audit_rows_company_resource", false, "`company`, `resource_type`, `resource_id`, `sequence`", "")
		return app.Save(auditRows)
	}, func(app core.App) error {
		auditRows, err := app.FindCollectionByNameOrId("ll_audit_rows")
		if err != nil {
			return err
		}
		auditRows.RemoveIndex("idx_ll_audit_rows_company_resource")
		if err := app.Save(auditRows); err != nil {
			return err
		}

		profiles, err := app.FindCollectionByNameOrId("employee_payroll_profiles")
		if err != nil {
			return err
		}
		profiles.Fields.RemoveByName("approver")
		if err := app.Save(profiles); err != nil {
			return err
		}

		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		for _, name := range []string{
			"portal_team_calendar", "payroll_contact_name", "payroll_contact_email",
			"payroll_contact_phone", "payroll_work_location",
		} {
			companies.Fields.RemoveByName(name)
		}
		return app.Save(companies)
	})
}
