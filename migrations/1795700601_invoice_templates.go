package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// invoiceTemplateEditLockResource registers the template editor/delete lease,
// matching Laravel's GuardsEditLockedForm and the index HoldsEditLock.
var invoiceTemplateEditLockResource = "invoice_templates"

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
		items, err := txApp.FindCollectionByNameOrId("items")
		if err != nil {
			return fmt.Errorf("find items collection: %w", err)
		}
		taxCodes, err := txApp.FindCollectionByNameOrId("tax_codes")
		if err != nil {
			return fmt.Errorf("find tax_codes collection: %w", err)
		}
		classifications, err := txApp.FindCollectionByNameOrId("classifications")
		if err != nil {
			return fmt.Errorf("find classifications collection: %w", err)
		}
		locations, err := txApp.FindCollectionByNameOrId("locations")
		if err != nil {
			return fmt.Errorf("find locations collection: %w", err)
		}

		templates := core.NewBaseCollection("invoice_templates")
		templates.Fields.Add(
			publicIDField(),
			singleRelation("company", companies.Id, true),
			&core.TextField{Name: "name", Required: true, Max: 255},
			&core.BoolField{Name: "is_active"},
			&core.DateField{Name: "deleted_at"},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		templates.AddIndex("idx_invoice_templates_public_id", true, "`public_id`", "")
		templates.AddIndex("idx_invoice_templates_company_active", false, "`company`, `is_active`", "")
		if err := txApp.Save(templates); err != nil {
			return fmt.Errorf("create invoice_templates collection: %w", err)
		}

		lines := core.NewBaseCollection("invoice_template_lines")
		lines.Fields.Add(
			publicIDField(),
			singleRelation("company", companies.Id, true),
			singleRelation("invoice_template", templates.Id, true),
			singleRelation("item", items.Id, false),
			singleRelation("account", accounts.Id, false),
			&core.TextField{Name: "description", Max: longTextMax},
			&core.TextField{Name: "quantity", Max: 32, Pattern: decimalQuantityPattern},
			centsField("unit_price_cents", true),
			&core.TextField{Name: "line_discount_pct", Max: 32},
			&core.TextField{Name: "line_markup_pct", Max: 32},
			singleRelation("tax_code", taxCodes.Id, false),
			singleRelation("secondary_tax_code", taxCodes.Id, false),
			singleRelation("class", classifications.Id, false),
			singleRelation("location", locations.Id, false),
			&core.NumberField{Name: "line_order", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(65535)},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		lines.AddIndex("idx_invoice_template_lines_public_id", true, "`public_id`", "")
		lines.AddIndex("idx_invoice_template_lines_template_order", false, "`invoice_template`, `line_order`", "")
		if err := txApp.Save(lines); err != nil {
			return fmt.Errorf("create invoice_template_lines collection: %w", err)
		}
		return appendEditLockResources(txApp, []string{invoiceTemplateEditLockResource})
	}, func(txApp core.App) error {
		if err := deleteEditLocksForResource(txApp, invoiceTemplateEditLockResource); err != nil {
			return err
		}
		if err := dropEditLockResources(txApp, []string{invoiceTemplateEditLockResource}); err != nil {
			return err
		}
		if err := deleteCollectionIfPresent(txApp, "invoice_template_lines"); err != nil {
			return err
		}
		return deleteCollectionIfPresent(txApp, "invoice_templates")
	})
}
