package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Posted sales and purchasing documents keep their journal identity when they
// are edited. Refunds link a negative receipt or a draft cheque back to the
// credit memo or payment they spend, and sales orders store the item, tax, and
// terms a fulfillment invoice copies.
func init() {
	m.Register(func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return fmt.Errorf("find companies collection: %w", err)
		}
		contacts, err := txApp.FindCollectionByNameOrId("contacts")
		if err != nil {
			return fmt.Errorf("find contacts collection: %w", err)
		}
		terms, err := txApp.FindCollectionByNameOrId("payment_terms")
		if err != nil {
			return fmt.Errorf("find payment_terms collection: %w", err)
		}
		items, err := txApp.FindCollectionByNameOrId("items")
		if err != nil {
			return fmt.Errorf("find items collection: %w", err)
		}
		taxCodes, err := txApp.FindCollectionByNameOrId("tax_codes")
		if err != nil {
			return fmt.Errorf("find tax_codes collection: %w", err)
		}
		invoices, err := txApp.FindCollectionByNameOrId("invoices")
		if err != nil {
			return fmt.Errorf("find invoices collection: %w", err)
		}
		creditMemos, err := txApp.FindCollectionByNameOrId("credit_memos")
		if err != nil {
			return fmt.Errorf("find credit_memos collection: %w", err)
		}
		receipts, err := txApp.FindCollectionByNameOrId("customer_receipts")
		if err != nil {
			return fmt.Errorf("find customer_receipts collection: %w", err)
		}
		if err := allowNegativeReceiptAmount(receipts); err != nil {
			return err
		}
		if err := txApp.Save(receipts); err != nil {
			return fmt.Errorf("allow negative customer receipt amounts: %w", err)
		}
		orders, err := txApp.FindCollectionByNameOrId("sales_orders")
		if err != nil {
			return fmt.Errorf("find sales_orders collection: %w", err)
		}
		bills, err := txApp.FindCollectionByNameOrId("bills")
		if err != nil {
			return fmt.Errorf("find bills collection: %w", err)
		}

		if err := addOptionalRelation(txApp, invoices, "sales_rep", contacts.Id, "idx_invoices_company_sales_rep"); err != nil {
			return err
		}
		if err := addOptionalRelation(txApp, invoices, "terms", terms.Id, "idx_invoices_company_terms"); err != nil {
			return err
		}
		if err := addOptionalRelation(txApp, creditMemos, "sales_rep", contacts.Id, "idx_credit_memos_company_sales_rep"); err != nil {
			return err
		}
		if err := addOptionalRelation(txApp, orders, "terms", terms.Id, "idx_sales_orders_company_terms"); err != nil {
			return err
		}
		if err := addOptionalRelation(txApp, orders, "sales_rep", contacts.Id, "idx_sales_orders_company_sales_rep"); err != nil {
			return err
		}
		if err := addOptionalRelation(txApp, bills, "terms", terms.Id, "idx_bills_company_terms"); err != nil {
			return err
		}
		if err := addOptionalRelation(txApp, receipts, "refunded_receipt", receipts.Id, "idx_customer_receipts_refunded_receipt"); err != nil {
			return err
		}
		if err := addOptionalRelation(txApp, receipts, "credit_memo", creditMemos.Id, "idx_customer_receipts_credit_memo"); err != nil {
			return err
		}
		if err := addOptionalRelation(txApp, receipts, "from_invoice", invoices.Id, "idx_customer_receipts_from_invoice"); err != nil {
			return err
		}
		// Cheque refund links (credit_memo, refunded_receipt, from_invoice) already
		// exist from 1795700029. This migration does not add or drop them.

		if err := addLineItemAndTax(txApp, "sales_order_lines", items.Id, taxCodes.Id, true); err != nil {
			return err
		}
		if err := addLineItemAndTax(txApp, "invoice_lines", items.Id, taxCodes.Id, true); err != nil {
			return err
		}
		if err := addLineItemAndTax(txApp, "bill_lines", items.Id, taxCodes.Id, false); err != nil {
			return err
		}
		_ = companies
		return nil
	}, func(txApp core.App) error {
		if err := dropLineItemAndTax(txApp, "bill_lines", false); err != nil {
			return err
		}
		if err := dropLineItemAndTax(txApp, "invoice_lines", true); err != nil {
			return err
		}
		if err := dropLineItemAndTax(txApp, "sales_order_lines", true); err != nil {
			return err
		}
		drops := []struct {
			collection string
			field      string
			index      string
		}{
			{"customer_receipts", "from_invoice", "idx_customer_receipts_from_invoice"},
			{"customer_receipts", "credit_memo", "idx_customer_receipts_credit_memo"},
			{"customer_receipts", "refunded_receipt", "idx_customer_receipts_refunded_receipt"},
			{"bills", "terms", "idx_bills_company_terms"},
			{"sales_orders", "sales_rep", "idx_sales_orders_company_sales_rep"},
			{"sales_orders", "terms", "idx_sales_orders_company_terms"},
			{"credit_memos", "sales_rep", "idx_credit_memos_company_sales_rep"},
			{"invoices", "terms", "idx_invoices_company_terms"},
			{"invoices", "sales_rep", "idx_invoices_company_sales_rep"},
		}
		for _, drop := range drops {
			if err := dropOptionalRelation(txApp, drop.collection, drop.field, drop.index); err != nil {
				return err
			}
		}
		receipts, err := txApp.FindCollectionByNameOrId("customer_receipts")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		amount, ok := receipts.Fields.GetByName("amount_cents").(*core.NumberField)
		if !ok || amount == nil {
			return fmt.Errorf("customer_receipts.amount_cents is not a number")
		}
		amount.Min = numberLimit(0)
		if err := txApp.Save(receipts); err != nil {
			return fmt.Errorf("restore non-negative customer receipt amounts: %w", err)
		}
		return nil
	})
}

func allowNegativeReceiptAmount(receipts *core.Collection) error {
	amount, ok := receipts.Fields.GetByName("amount_cents").(*core.NumberField)
	if !ok || amount == nil {
		return fmt.Errorf("customer_receipts.amount_cents is not a number")
	}
	amount.Min = numberLimit(-maxSafeNumber)
	return nil
}

func addOptionalRelation(txApp core.App, col *core.Collection, name, collectionID, index string) error {
	if col.Fields.GetByName(name) == nil {
		col.Fields.Add(singleRelation(name, collectionID, false))
	}
	col.AddIndex(index, false, "`company`, `"+name+"`", "`"+name+"` != ''")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("add %s.%s: %w", col.Name, name, err)
	}
	return nil
}

func dropOptionalRelation(txApp core.App, collection, field, index string) error {
	col, err := txApp.FindCollectionByNameOrId(collection)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	col.RemoveIndex(index)
	col.Fields.RemoveByName(field)
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("drop %s.%s: %w", collection, field, err)
	}
	return nil
}

func addLineItemAndTax(txApp core.App, collection, itemsID, taxCodesID string, withTax bool) error {
	col, err := txApp.FindCollectionByNameOrId(collection)
	if err != nil {
		return fmt.Errorf("find %s collection: %w", collection, err)
	}
	if col.Fields.GetByName("item") == nil {
		col.Fields.Add(singleRelation("item", itemsID, false))
		col.AddIndex("idx_"+collection+"_item", false, "`item`", "`item` != ''")
	}
	if withTax {
		if col.Fields.GetByName("tax_code") == nil {
			col.Fields.Add(singleRelation("tax_code", taxCodesID, false))
		}
		if col.Fields.GetByName("secondary_tax_code") == nil {
			col.Fields.Add(singleRelation("secondary_tax_code", taxCodesID, false))
		}
		if col.Fields.GetByName("secondary_tax_cents") == nil {
			col.Fields.Add(centsField("secondary_tax_cents", true))
		}
	}
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("add %s item and tax fields: %w", collection, err)
	}
	return nil
}

func dropLineItemAndTax(txApp core.App, collection string, withTax bool) error {
	col, err := txApp.FindCollectionByNameOrId(collection)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	col.RemoveIndex("idx_" + collection + "_item")
	col.Fields.RemoveByName("item")
	if withTax {
		col.Fields.RemoveByName("secondary_tax_cents")
		col.Fields.RemoveByName("secondary_tax_code")
		col.Fields.RemoveByName("tax_code")
	}
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("drop %s item and tax fields: %w", collection, err)
	}
	return nil
}
