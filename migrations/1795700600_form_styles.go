package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// formStyleEditLockResource registers the settings-list editor lease, matching
// Laravel's HoldsEditLock on pages::settings.lists.form-styles.
var formStyleEditLockResource = "form_styles"

// invoiceFormStyleLayouts are the InvoiceLayout cases a form style can print
// with. Existing styles without a layout print classic.
var invoiceFormStyleLayouts = []string{"classic", "airy"}

func init() {
	m.Register(func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return fmt.Errorf("find companies collection: %w", err)
		}
		invoices, err := txApp.FindCollectionByNameOrId("invoices")
		if err != nil {
			return fmt.Errorf("find invoices collection: %w", err)
		}
		styles := core.NewBaseCollection("form_styles")
		styles.Fields.Add(
			publicIDField(),
			singleRelation("company", companies.Id, true),
			&core.TextField{Name: "name", Required: true, Max: 255},
			&core.SelectField{Name: "layout", Values: invoiceFormStyleLayouts, MaxSelect: 1},
			&core.BoolField{Name: "show_logo"},
			&core.TextField{Name: "accent_color", Max: 7},
			&core.TextField{Name: "footer_message", Max: longTextMax},
			&core.BoolField{Name: "is_default"},
			&core.BoolField{Name: "is_active"},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		styles.AddIndex("idx_form_styles_public_id", true, "`public_id`", "")
		styles.AddIndex("idx_form_styles_company_active", false, "`company`, `is_active`", "")
		if err := txApp.Save(styles); err != nil {
			return fmt.Errorf("create form_styles collection: %w", err)
		}
		if invoices.Fields.GetByName("form_style") == nil {
			invoices.Fields.Add(singleRelation("form_style", styles.Id, false))
			if err := txApp.Save(invoices); err != nil {
				return fmt.Errorf("add invoices.form_style: %w", err)
			}
		}
		return appendEditLockResources(txApp, []string{formStyleEditLockResource})
	}, func(txApp core.App) error {
		if err := deleteEditLocksForResource(txApp, formStyleEditLockResource); err != nil {
			return err
		}
		if err := dropEditLockResources(txApp, []string{formStyleEditLockResource}); err != nil {
			return err
		}
		invoices, err := txApp.FindCollectionByNameOrId("invoices")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("find invoices collection: %w", err)
		}
		if invoices.Fields.GetByName("form_style") != nil {
			invoices.Fields.RemoveByName("form_style")
			if err := txApp.Save(invoices); err != nil {
				return fmt.Errorf("drop invoices.form_style: %w", err)
			}
		}
		return deleteCollectionIfPresent(txApp, "form_styles")
	})
}
