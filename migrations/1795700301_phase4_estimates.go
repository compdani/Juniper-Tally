package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// estimateEditLockResources are appended after purchase orders and vendor
// credits so edit_locks.resource stays aligned with
// internal/editlock.SupportedResources.
var estimateEditLockResources = []string{"estimates"}

func init() {
	m.Register(func(txApp core.App) error {
		if err := createEstimateCollections(txApp); err != nil {
			return err
		}
		return appendEditLockResources(txApp, estimateEditLockResources)
	}, func(txApp core.App) error {
		for _, resource := range estimateEditLockResources {
			if err := deleteEditLocksForResource(txApp, resource); err != nil {
				return err
			}
		}
		if err := dropEditLockResources(txApp, estimateEditLockResources); err != nil {
			return err
		}
		for _, name := range []string{"estimate_lines", "estimates"} {
			if err := deleteCollectionIfPresent(txApp, name); err != nil {
				return err
			}
		}
		return nil
	})
}

func createEstimateCollections(txApp core.App) error {
	if _, err := txApp.FindCollectionByNameOrId("estimates"); err == nil {
		return nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	companies, err := txApp.FindCollectionByNameOrId("companies")
	if err != nil {
		return fmt.Errorf("find companies collection: %w", err)
	}
	contacts, err := txApp.FindCollectionByNameOrId("contacts")
	if err != nil {
		return fmt.Errorf("find contacts collection: %w", err)
	}
	accounts, err := txApp.FindCollectionByNameOrId("accounts")
	if err != nil {
		return fmt.Errorf("find accounts collection: %w", err)
	}
	paymentTerms, err := txApp.FindCollectionByNameOrId("payment_terms")
	if err != nil {
		return fmt.Errorf("find payment_terms collection: %w", err)
	}
	taxCodes, err := txApp.FindCollectionByNameOrId("tax_codes")
	if err != nil {
		return fmt.Errorf("find tax_codes collection: %w", err)
	}
	items, err := txApp.FindCollectionByNameOrId("items")
	if err != nil {
		return fmt.Errorf("find items collection: %w", err)
	}
	invoices, err := txApp.FindCollectionByNameOrId("invoices")
	if err != nil {
		return fmt.Errorf("find invoices collection: %w", err)
	}
	salesOrders, err := txApp.FindCollectionByNameOrId("sales_orders")
	if err != nil {
		return fmt.Errorf("find sales_orders collection: %w", err)
	}

	estimates := core.NewBaseCollection("estimates")
	estimates.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("contact", contacts.Id, true),
		singleRelation("sales_rep", contacts.Id, false),
		&core.TextField{Name: "estimate_no", Required: true, Max: 40},
		&core.TextField{Name: "estimate_date", Required: true, Max: 10, Pattern: isoDatePattern},
		&core.TextField{Name: "expires_on", Max: 10, Pattern: isoDatePattern},
		singleRelation("terms", paymentTerms.Id, false),
		&core.SelectField{
			Name:      "status",
			Values:    []string{"pending", "accepted", "rejected", "converted", "expired"},
			Required:  true,
			MaxSelect: 1,
		},
		centsField("subtotal_cents", true),
		centsField("tax_cents", true),
		centsField("total_cents", true),
		&core.TextField{Name: "memo", Max: longTextMax},
		&core.TextField{Name: "customer_message", Max: longTextMax},
		&core.TextField{Name: "customer_po", Max: 100},
		singleRelation("converted_invoice", invoices.Id, false),
		singleRelation("converted_sales_order", salesOrders.Id, false),
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		&core.DateField{Name: "deleted_at"},
	)
	estimates.AddIndex("idx_estimates_public_id", true, "`public_id`", "")
	estimates.AddIndex("idx_estimates_company_no", true, "`company`, `estimate_no`", "")
	estimates.AddIndex("idx_estimates_company_contact", false, "`company`, `contact`", "")
	estimates.AddIndex("idx_estimates_company_status", false, "`company`, `status`", "")
	estimates.AddIndex("idx_estimates_company_date", false, "`company`, `estimate_date`", "")
	estimates.AddIndex("idx_estimates_company_expires", false, "`company`, `expires_on`", "")
	if err := txApp.Save(estimates); err != nil {
		return fmt.Errorf("create estimates collection: %w", err)
	}

	lines := core.NewBaseCollection("estimate_lines")
	lines.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("estimate", estimates.Id, true),
		singleRelation("item", items.Id, false),
		singleRelation("account", accounts.Id, true),
		&core.TextField{Name: "description", Max: longTextMax},
		&core.TextField{Name: "service_date", Max: 10, Pattern: isoDatePattern},
		&core.TextField{Name: "quantity", Required: true, Max: 32, Pattern: decimalQuantityPattern},
		centsField("unit_price_cents", true),
		centsField("line_discount_cents", true),
		&core.TextField{Name: "line_discount_pct", Max: 32, Pattern: decimalRatePattern},
		singleRelation("tax_code", taxCodes.Id, false),
		singleRelation("secondary_tax_code", taxCodes.Id, false),
		centsField("line_subtotal_cents", true),
		centsField("line_tax_cents", true),
		centsField("secondary_tax_cents", true),
		centsField("line_total_cents", true),
		&core.NumberField{Name: "line_order", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(65535)},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	lines.AddIndex("idx_estimate_lines_public_id", true, "`public_id`", "")
	lines.AddIndex("idx_estimate_lines_estimate", false, "`estimate`, `line_order`", "")
	lines.AddIndex("idx_estimate_lines_company_account", false, "`company`, `account`", "")
	if err := txApp.Save(lines); err != nil {
		return fmt.Errorf("create estimate_lines collection: %w", err)
	}
	return nil
}
