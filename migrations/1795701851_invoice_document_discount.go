package migrations

import (
	"database/sql"
	"errors"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// invoiceDocumentDiscountFields carry Laravel's invoice-level discount, applied
// after the lines and posted as its own contra-revenue debit by InvoicePoster.
var invoiceDocumentDiscountFields = []string{"document_discount_cents", "document_discount_pct"}

func init() {
	m.Register(func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("invoices")
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		changed := false
		if col.Fields.GetByName("document_discount_cents") == nil {
			col.Fields.Add(centsField("document_discount_cents", false))
			changed = true
		}
		if col.Fields.GetByName("document_discount_pct") == nil {
			col.Fields.Add(&core.TextField{Name: "document_discount_pct", Max: 32, Pattern: decimalQuantityPattern})
			changed = true
		}
		if !changed {
			return nil
		}
		return txApp.Save(col)
	}, func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("invoices")
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		for _, name := range invoiceDocumentDiscountFields {
			col.Fields.RemoveByName(name)
		}
		return txApp.Save(col)
	})
}
