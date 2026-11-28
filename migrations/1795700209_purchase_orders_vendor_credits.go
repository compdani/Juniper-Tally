package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// purchasingDocumentEditLockResources are appended after companies so the
// edit_locks resource select stays aligned with internal/editlock.SupportedResources.
var purchasingDocumentEditLockResources = []string{"purchase_orders", "vendor_credits"}

func init() {
	m.Register(func(txApp core.App) error {
		if err := createPurchaseOrderCollections(txApp); err != nil {
			return err
		}
		if err := linkBillsToPurchaseOrders(txApp); err != nil {
			return err
		}
		if err := createVendorCreditCollections(txApp); err != nil {
			return err
		}
		return appendEditLockResources(txApp, purchasingDocumentEditLockResources)
	}, func(txApp core.App) error {
		if err := unlinkBillsFromPurchaseOrders(txApp); err != nil {
			return err
		}
		for _, name := range []string{
			"vendor_credit_lines", "vendor_credits",
			"purchase_order_lines", "purchase_orders",
		} {
			if err := deleteCollectionIfPresent(txApp, name); err != nil {
				return err
			}
		}
		for _, resource := range purchasingDocumentEditLockResources {
			if err := deleteEditLocksForResource(txApp, resource); err != nil {
				return err
			}
		}
		return dropEditLockResources(txApp, purchasingDocumentEditLockResources)
	})
}

func createPurchaseOrderCollections(txApp core.App) error {
	if _, err := txApp.FindCollectionByNameOrId("purchase_orders"); err == nil {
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
	items, err := txApp.FindCollectionByNameOrId("items")
	if err != nil {
		return fmt.Errorf("find items collection: %w", err)
	}
	taxCodes, err := txApp.FindCollectionByNameOrId("tax_codes")
	if err != nil {
		return fmt.Errorf("find tax_codes collection: %w", err)
	}
	terms, err := txApp.FindCollectionByNameOrId("payment_terms")
	if err != nil {
		return fmt.Errorf("find payment_terms collection: %w", err)
	}

	col := core.NewBaseCollection("purchase_orders")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("contact", contacts.Id, true),
		&core.TextField{Name: "po_no", Required: true, Max: 50},
		&core.TextField{Name: "po_date", Required: true, Max: 10, Pattern: isoDatePattern},
		&core.TextField{Name: "expected_date", Max: 10, Pattern: isoDatePattern},
		singleRelation("terms", terms.Id, false),
		&core.SelectField{Name: "status", Values: []string{"open", "cancelled"}, Required: true, MaxSelect: 1},
		centsField("subtotal_cents", true),
		centsField("tax_cents", true),
		centsField("total_cents", true),
		&core.TextField{Name: "memo", Max: longTextMax},
		&core.TextField{Name: "vendor_message", Max: longTextMax},
		&core.TextField{Name: "ship_to", Max: longTextMax},
		&core.DateField{Name: "deleted_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_purchase_orders_public_id", true, "`public_id`", "")
	col.AddIndex("idx_purchase_orders_company_no", true, "`company`, `po_no`", "")
	col.AddIndex("idx_purchase_orders_company_date", false, "`company`, `po_date`", "")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create purchase_orders collection: %w", err)
	}

	lines := core.NewBaseCollection("purchase_order_lines")
	lines.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("purchase_order", col.Id, true),
		singleRelation("account", accounts.Id, true),
		singleRelation("item", items.Id, false),
		&core.TextField{Name: "description", Max: longTextMax},
		&core.TextField{Name: "quantity", Required: true, Max: 32, Pattern: decimalQuantityPattern},
		centsField("unit_price_cents", true),
		centsField("line_discount_cents", true),
		&core.TextField{Name: "line_discount_pct", Max: 32, Pattern: decimalQuantityPattern},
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
	lines.AddIndex("idx_purchase_order_lines_public_id", true, "`public_id`", "")
	lines.AddIndex("idx_purchase_order_lines_order", false, "`purchase_order`, `line_order`", "")
	if err := txApp.Save(lines); err != nil {
		return fmt.Errorf("create purchase_order_lines collection: %w", err)
	}
	return nil
}

func linkBillsToPurchaseOrders(txApp core.App) error {
	orders, err := txApp.FindCollectionByNameOrId("purchase_orders")
	if err != nil {
		return fmt.Errorf("find purchase_orders collection: %w", err)
	}
	orderLines, err := txApp.FindCollectionByNameOrId("purchase_order_lines")
	if err != nil {
		return fmt.Errorf("find purchase_order_lines collection: %w", err)
	}
	bills, err := txApp.FindCollectionByNameOrId("bills")
	if err != nil {
		return fmt.Errorf("find bills collection: %w", err)
	}
	if bills.Fields.GetByName("purchase_order") == nil {
		bills.Fields.Add(singleRelation("purchase_order", orders.Id, false))
		if err := txApp.Save(bills); err != nil {
			return fmt.Errorf("add bills.purchase_order: %w", err)
		}
	}
	lines, err := txApp.FindCollectionByNameOrId("bill_lines")
	if err != nil {
		return fmt.Errorf("find bill_lines collection: %w", err)
	}
	if lines.Fields.GetByName("purchase_order_line") == nil {
		lines.Fields.Add(singleRelation("purchase_order_line", orderLines.Id, false))
		lines.AddIndex("idx_bill_lines_purchase_order_line", false, "`purchase_order_line`", "")
		if err := txApp.Save(lines); err != nil {
			return fmt.Errorf("add bill_lines.purchase_order_line: %w", err)
		}
	}
	return nil
}

func unlinkBillsFromPurchaseOrders(txApp core.App) error {
	if lines, err := txApp.FindCollectionByNameOrId("bill_lines"); err == nil {
		if lines.Fields.GetByName("purchase_order_line") != nil {
			lines.Fields.RemoveByName("purchase_order_line")
			lines.RemoveIndex("idx_bill_lines_purchase_order_line")
			if err := txApp.Save(lines); err != nil {
				return fmt.Errorf("drop bill_lines.purchase_order_line: %w", err)
			}
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if bills, err := txApp.FindCollectionByNameOrId("bills"); err == nil {
		if bills.Fields.GetByName("purchase_order") != nil {
			bills.Fields.RemoveByName("purchase_order")
			if err := txApp.Save(bills); err != nil {
				return fmt.Errorf("drop bills.purchase_order: %w", err)
			}
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

func createVendorCreditCollections(txApp core.App) error {
	if _, err := txApp.FindCollectionByNameOrId("vendor_credits"); err == nil {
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
	items, err := txApp.FindCollectionByNameOrId("items")
	if err != nil {
		return fmt.Errorf("find items collection: %w", err)
	}
	taxCodes, err := txApp.FindCollectionByNameOrId("tax_codes")
	if err != nil {
		return fmt.Errorf("find tax_codes collection: %w", err)
	}
	journals, err := txApp.FindCollectionByNameOrId("journal_entries")
	if err != nil {
		return fmt.Errorf("find journal_entries collection: %w", err)
	}
	users, err := txApp.FindCollectionByNameOrId("users")
	if err != nil {
		return fmt.Errorf("find users collection: %w", err)
	}

	col := core.NewBaseCollection("vendor_credits")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("contact", contacts.Id, true),
		&core.TextField{Name: "vendor_credit_no", Required: true, Max: 50},
		&core.TextField{Name: "vendor_credit_date", Required: true, Max: 10, Pattern: isoDatePattern},
		&core.SelectField{Name: "status", Values: []string{"draft", "posted", "void"}, Required: true, MaxSelect: 1},
		centsField("subtotal_cents", true),
		centsField("tax_cents", true),
		centsField("total_cents", true),
		&core.TextField{Name: "currency_code", Max: 3},
		&core.TextField{Name: "fx_rate", Max: 32, Pattern: decimalRatePattern},
		centsField("home_total_cents", true),
		&core.BoolField{Name: "has_home_total_cents"},
		&core.BoolField{Name: "is_opening_balance"},
		&core.TextField{Name: "memo", Max: longTextMax},
		&core.TextField{Name: "vendor_message", Max: longTextMax},
		&core.DateField{Name: "posted_at"},
		singleRelation("posted_by_user", users.Id, false),
		&core.DateField{Name: "voided_at"},
		singleRelation("voided_by_user", users.Id, false),
		singleRelation("journal_entry", journals.Id, false),
		&core.DateField{Name: "deleted_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_vendor_credits_public_id", true, "`public_id`", "")
	col.AddIndex("idx_vendor_credits_company_no", true, "`company`, `vendor_credit_no`", "")
	col.AddIndex("idx_vendor_credits_company_date", false, "`company`, `vendor_credit_date`", "")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create vendor_credits collection: %w", err)
	}

	lines := core.NewBaseCollection("vendor_credit_lines")
	lines.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("vendor_credit", col.Id, true),
		singleRelation("account", accounts.Id, true),
		singleRelation("item", items.Id, false),
		&core.TextField{Name: "description", Max: longTextMax},
		&core.TextField{Name: "service_date", Max: 10, Pattern: isoDatePattern},
		&core.TextField{Name: "quantity", Required: true, Max: 32, Pattern: decimalQuantityPattern},
		centsField("unit_price_cents", true),
		centsField("line_discount_cents", true),
		&core.TextField{Name: "line_discount_pct", Max: 32, Pattern: decimalQuantityPattern},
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
	lines.AddIndex("idx_vendor_credit_lines_public_id", true, "`public_id`", "")
	lines.AddIndex("idx_vendor_credit_lines_credit", false, "`vendor_credit`, `line_order`", "")
	if err := txApp.Save(lines); err != nil {
		return fmt.Errorf("create vendor_credit_lines collection: %w", err)
	}
	return nil
}
