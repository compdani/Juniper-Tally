package migrations

import (
	"database/sql"
	"errors"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// chequeLineTaxOverrideFields persist the operator's exact tax amounts so a
// re-edited cheque reproduces them, matching Laravel ChequeLine
// tax_override_cents / secondary_tax_override_cents.
var chequeLineTaxOverrideFields = []string{
	"has_tax_override", "tax_override_cents", "has_secondary_tax_override", "secondary_tax_override_cents",
}

func init() {
	m.Register(func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("cheque_lines")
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
		col, err := txApp.FindCollectionByNameOrId("cheque_lines")
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		for _, name := range chequeLineTaxOverrideFields {
			col.Fields.RemoveByName(name)
		}
		return txApp.Save(col)
	})
}
