package migrations

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// phase4DocumentEditLockResources are appended to edit_locks.resource after
// credit memos so the select stays aligned with internal/editlock.SupportedResources.
// Down removes only these leases and the sales-order and transfer collections
// this migration creates.
var phase4DocumentEditLockResources = []string{
	"customer_receipts",
	"sales_orders",
	"bills",
	"bill_payments",
	"transfers",
}

func init() {
	m.Register(func(txApp core.App) error {
		if err := createSalesOrderCollections(txApp); err != nil {
			return err
		}
		if err := createTransfersCollection(txApp); err != nil {
			return err
		}
		if err := linkInvoicesToSalesOrders(txApp); err != nil {
			return err
		}
		return appendEditLockResources(txApp, phase4DocumentEditLockResources)
	}, func(txApp core.App) error {
		if err := unlinkInvoicesFromSalesOrders(txApp); err != nil {
			return err
		}
		for _, name := range []string{"transfers", "sales_order_lines", "sales_orders"} {
			if err := deleteCollectionIfPresent(txApp, name); err != nil {
				return err
			}
		}
		for _, resource := range phase4DocumentEditLockResources {
			if err := deleteEditLocksForResource(txApp, resource); err != nil {
				return err
			}
		}
		return dropEditLockResources(txApp, phase4DocumentEditLockResources)
	})
}

func createSalesOrderCollections(txApp core.App) error {
	if _, err := txApp.FindCollectionByNameOrId("sales_orders"); err == nil {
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

	col := core.NewBaseCollection("sales_orders")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("contact", contacts.Id, true),
		&core.TextField{Name: "order_no", Required: true, Max: 50},
		&core.TextField{Name: "order_date", Required: true, Max: 10, Pattern: isoDatePattern},
		&core.TextField{Name: "expected_date", Max: 10, Pattern: isoDatePattern},
		&core.SelectField{Name: "status", Values: []string{"open", "cancelled"}, Required: true, MaxSelect: 1},
		centsField("subtotal_cents", true),
		centsField("tax_cents", true),
		centsField("total_cents", true),
		&core.TextField{Name: "memo", Max: longTextMax},
		&core.TextField{Name: "customer_message", Max: longTextMax},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_sales_orders_public_id", true, "`public_id`", "")
	col.AddIndex("idx_sales_orders_company_no", true, "`company`, `order_no`", "")
	col.AddIndex("idx_sales_orders_company_date", false, "`company`, `order_date`", "")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create sales_orders collection: %w", err)
	}

	lines := core.NewBaseCollection("sales_order_lines")
	lines.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("sales_order", col.Id, true),
		singleRelation("account", accounts.Id, true),
		&core.TextField{Name: "description", Max: longTextMax},
		&core.TextField{Name: "quantity", Required: true, Max: 32, Pattern: decimalQuantityPattern},
		centsField("unit_price_cents", true),
		centsField("line_subtotal_cents", true),
		centsField("line_tax_cents", true),
		centsField("line_total_cents", true),
		&core.NumberField{Name: "line_order", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(65535)},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	lines.AddIndex("idx_sales_order_lines_public_id", true, "`public_id`", "")
	lines.AddIndex("idx_sales_order_lines_order", false, "`sales_order`, `line_order`", "")
	if err := txApp.Save(lines); err != nil {
		return fmt.Errorf("create sales_order_lines collection: %w", err)
	}
	return nil
}

func createTransfersCollection(txApp core.App) error {
	if _, err := txApp.FindCollectionByNameOrId("transfers"); err == nil {
		return nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	companies, err := txApp.FindCollectionByNameOrId("companies")
	if err != nil {
		return fmt.Errorf("find companies collection: %w", err)
	}
	accounts, err := txApp.FindCollectionByNameOrId("accounts")
	if err != nil {
		return fmt.Errorf("find accounts collection: %w", err)
	}
	journals, err := txApp.FindCollectionByNameOrId("journal_entries")
	if err != nil {
		return fmt.Errorf("find journal_entries collection: %w", err)
	}
	users, err := txApp.FindCollectionByNameOrId("users")
	if err != nil {
		return fmt.Errorf("find users collection: %w", err)
	}
	col := core.NewBaseCollection("transfers")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("from_account", accounts.Id, true),
		singleRelation("to_account", accounts.Id, true),
		&core.TextField{Name: "transfer_no", Required: true, Max: 40},
		&core.TextField{Name: "transfer_date", Required: true, Max: 10, Pattern: isoDatePattern},
		&core.TextField{Name: "memo", Max: longTextMax},
		centsField("from_amount_cents", false),
		centsField("to_amount_cents", false),
		&core.TextField{Name: "from_currency_code", Max: 3},
		&core.TextField{Name: "to_currency_code", Max: 3},
		&core.TextField{Name: "from_fx_rate", Max: 32, Pattern: decimalRatePattern},
		&core.TextField{Name: "to_fx_rate", Max: 32, Pattern: decimalRatePattern},
		centsField("home_amount_cents", false),
		&core.BoolField{Name: "has_home_amount_cents"},
		&core.SelectField{Name: "status", Values: []string{"draft", "posted", "voided"}, Required: true, MaxSelect: 1},
		singleRelation("journal_entry", journals.Id, false),
		&core.DateField{Name: "posted_at"},
		singleRelation("posted_by_user", users.Id, false),
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_transfers_public_id", true, "`public_id`", "")
	col.AddIndex("idx_transfers_company_no", true, "`company`, `transfer_no`", "")
	col.AddIndex("idx_transfers_company_date", false, "`company`, `transfer_date`", "")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create transfers collection: %w", err)
	}
	return nil
}

func linkInvoicesToSalesOrders(txApp core.App) error {
	orders, err := txApp.FindCollectionByNameOrId("sales_orders")
	if err != nil {
		return fmt.Errorf("find sales_orders collection: %w", err)
	}
	orderLines, err := txApp.FindCollectionByNameOrId("sales_order_lines")
	if err != nil {
		return fmt.Errorf("find sales_order_lines collection: %w", err)
	}
	invoices, err := txApp.FindCollectionByNameOrId("invoices")
	if err != nil {
		return fmt.Errorf("find invoices collection: %w", err)
	}
	if invoices.Fields.GetByName("sales_order") == nil {
		invoices.Fields.Add(singleRelation("sales_order", orders.Id, false))
		if err := txApp.Save(invoices); err != nil {
			return fmt.Errorf("add invoices.sales_order: %w", err)
		}
	}
	lines, err := txApp.FindCollectionByNameOrId("invoice_lines")
	if err != nil {
		return fmt.Errorf("find invoice_lines collection: %w", err)
	}
	if lines.Fields.GetByName("sales_order_line") == nil {
		lines.Fields.Add(singleRelation("sales_order_line", orderLines.Id, false))
		lines.AddIndex("idx_invoice_lines_sales_order_line", false, "`sales_order_line`", "")
		if err := txApp.Save(lines); err != nil {
			return fmt.Errorf("add invoice_lines.sales_order_line: %w", err)
		}
	}
	return nil
}

func unlinkInvoicesFromSalesOrders(txApp core.App) error {
	if lines, err := txApp.FindCollectionByNameOrId("invoice_lines"); err == nil {
		if lines.Fields.GetByName("sales_order_line") != nil {
			lines.Fields.RemoveByName("sales_order_line")
			lines.RemoveIndex("idx_invoice_lines_sales_order_line")
			if err := txApp.Save(lines); err != nil {
				return fmt.Errorf("drop invoice_lines.sales_order_line: %w", err)
			}
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if invoices, err := txApp.FindCollectionByNameOrId("invoices"); err == nil {
		if invoices.Fields.GetByName("sales_order") != nil {
			invoices.Fields.RemoveByName("sales_order")
			if err := txApp.Save(invoices); err != nil {
				return fmt.Errorf("drop invoices.sales_order: %w", err)
			}
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

func appendEditLockResources(txApp core.App, resources []string) error {
	current, err := editLockResourceValues(txApp)
	if err != nil {
		return err
	}
	next := append([]string(nil), current...)
	changed := false
	for _, resource := range resources {
		if slices.Contains(next, resource) {
			continue
		}
		next = append(next, resource)
		changed = true
	}
	if !changed {
		return nil
	}
	return setEditLockResources(txApp, next)
}

func dropEditLockResources(txApp core.App, resources []string) error {
	current, err := editLockResourceValues(txApp)
	if err != nil {
		return err
	}
	drop := map[string]bool{}
	for _, resource := range resources {
		drop[resource] = true
	}
	next := make([]string, 0, len(current))
	for _, value := range current {
		if !drop[value] {
			next = append(next, value)
		}
	}
	return setEditLockResources(txApp, next)
}

func deleteCollectionIfPresent(txApp core.App, name string) error {
	col, err := txApp.FindCollectionByNameOrId(name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := txApp.Delete(col); err != nil {
		return fmt.Errorf("delete %s collection: %w", name, err)
	}
	return nil
}
