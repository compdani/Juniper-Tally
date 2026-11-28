package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Phase 4 journal-entry templates mirror Laravel's journal_entry_templates and
// journal_entry_template_lines tables. A template stores a reusable set of
// home-currency journal lines; it may be unbalanced and a line may have no
// account yet. Accounts and all API rules stay locked because every read and
// write goes through the staff Go routes.
//
// Laravel's class_id, location_id and fund_id line columns are intentionally
// absent until the reporting-dimension collections exist. They can be added by
// a follow-up migration without rewriting a stored template.
func init() {
	m.Register(func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return fmt.Errorf("find companies collection: %w", err)
		}
		accounts, err := txApp.FindCollectionByNameOrId("accounts")
		if err != nil {
			return fmt.Errorf("find accounts collection: %w", err)
		}

		templates := core.NewBaseCollection("journal_entry_templates")
		company := singleRelation("company", companies.Id, true)
		company.CascadeDelete = true
		templates.Fields.Add(
			publicIDField(),
			company,
			&core.TextField{Name: "name", Required: true, Max: 255},
			&core.BoolField{Name: "is_active"},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		templates.AddIndex("idx_journal_entry_templates_public_id", true, "`public_id`", "")
		templates.AddIndex("idx_journal_entry_templates_company_active", false, "`company`, `is_active`", "")
		if err := txApp.Save(templates); err != nil {
			return fmt.Errorf("create journal_entry_templates collection: %w", err)
		}

		lines := core.NewBaseCollection("journal_entry_template_lines")
		lineCompany := singleRelation("company", companies.Id, true)
		lineCompany.CascadeDelete = true
		template := singleRelation("template", templates.Id, true)
		template.CascadeDelete = true
		lines.Fields.Add(
			lineCompany,
			template,
			singleRelation("account", accounts.Id, false),
			centsField("debit_cents", false),
			centsField("credit_cents", false),
			&core.TextField{Name: "memo", Max: longTextMax},
			&core.NumberField{Name: "line_order", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(maxSafeNumber)},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		lines.AddIndex("idx_journal_entry_template_lines_template_order", false, "`template`, `line_order`", "")
		if err := txApp.Save(lines); err != nil {
			return fmt.Errorf("create journal_entry_template_lines collection: %w", err)
		}
		return nil
	}, func(txApp core.App) error {
		for _, name := range []string{"journal_entry_template_lines", "journal_entry_templates"} {
			col, err := txApp.FindCollectionByNameOrId(name)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			if err := txApp.Delete(col); err != nil {
				return fmt.Errorf("delete %s collection: %w", name, err)
			}
		}
		return nil
	})
}
