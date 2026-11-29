package migrations

import (
	"database/sql"
	"errors"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// billLineTaxOverrideFields persist the operator's exact tax amounts on a bill
// line so reopening a bill reproduces them, matching Laravel BillLine
// tax_override_cents / secondary_tax_override_cents. PocketBase number fields
// are non-null, so each slot carries a has_ flag like expense_lines and
// cheque_lines do.
var billLineTaxOverrideFields = []string{
	"has_tax_override", "tax_override_cents",
	"has_secondary_tax_override", "secondary_tax_override_cents",
}

func init() {
	m.Register(func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("bill_lines")
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		changed := false
		if col.Fields.GetByName("has_tax_override") == nil {
			col.Fields.Add(&core.BoolField{Name: "has_tax_override"})
			changed = true
		}
		if col.Fields.GetByName("tax_override_cents") == nil {
			col.Fields.Add(centsField("tax_override_cents", true))
			changed = true
		}
		if col.Fields.GetByName("has_secondary_tax_override") == nil {
			col.Fields.Add(&core.BoolField{Name: "has_secondary_tax_override"})
			changed = true
		}
		if col.Fields.GetByName("secondary_tax_override_cents") == nil {
			col.Fields.Add(centsField("secondary_tax_override_cents", true))
			changed = true
		}
		if !changed {
			return nil
		}
		return txApp.Save(col)
	}, func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("bill_lines")
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		for _, name := range billLineTaxOverrideFields {
			col.Fields.RemoveByName(name)
		}
		return txApp.Save(col)
	})
}
