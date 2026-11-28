package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// documentLineDiscountFields are the line tables that carry Laravel's per-line
// discount columns but were created without them in the port. Markup exists on
// invoice lines only, matching Laravel's invoice_lines columns.
var documentLineDiscountFields = []string{
	"invoice_lines",
	"credit_memo_lines",
	"sales_order_lines",
	"bill_lines",
}

var documentLineMarkupCollections = map[string]bool{
	"invoice_lines": true,
}

func init() {
	m.Register(func(txApp core.App) error {
		for _, name := range documentLineDiscountFields {
			col, err := txApp.FindCollectionByNameOrId(name)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			changed := false
			if col.Fields.GetByName("line_discount_cents") == nil {
				col.Fields.Add(centsField("line_discount_cents", true))
				changed = true
			}
			if col.Fields.GetByName("line_discount_pct") == nil {
				col.Fields.Add(&core.TextField{Name: "line_discount_pct", Max: 32})
				changed = true
			}
			if documentLineMarkupCollections[name] {
				if col.Fields.GetByName("line_markup_cents") == nil {
					col.Fields.Add(centsField("line_markup_cents", true))
					changed = true
				}
				if col.Fields.GetByName("line_markup_pct") == nil {
					col.Fields.Add(&core.TextField{Name: "line_markup_pct", Max: 32})
					changed = true
				}
			}
			if changed {
				if err := txApp.Save(col); err != nil {
					return fmt.Errorf("add discounts to %s: %w", name, err)
				}
			}
		}
		return nil
	}, func(txApp core.App) error {
		for _, name := range documentLineDiscountFields {
			col, err := txApp.FindCollectionByNameOrId(name)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			changed := false
			for _, field := range []string{"line_discount_cents", "line_discount_pct", "line_markup_cents", "line_markup_pct"} {
				if col.Fields.GetByName(field) != nil {
					col.Fields.RemoveByName(field)
					changed = true
				}
			}
			if changed {
				if err := txApp.Save(col); err != nil {
					return fmt.Errorf("remove discounts from %s: %w", name, err)
				}
			}
		}
		return nil
	})
}
