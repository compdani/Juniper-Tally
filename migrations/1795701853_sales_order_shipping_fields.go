package migrations

import (
	"database/sql"
	"errors"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// salesOrderShippingFields are the QuickBooks document-header columns Laravel's
// sales-order form carries but the first PocketBase collection omitted. The
// sales_rep and terms relations already exist (migration 1795700204), so this
// step only adds the five scalar fields and its down step only removes those.
var salesOrderShippingFields = []string{
	"customer_po", "ship_date", "ship_via", "fob", "tracking_no",
}

func init() {
	m.Register(func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("sales_orders")
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		changed := false
		for _, field := range []core.Field{
			&core.TextField{Name: "customer_po", Max: 100},
			&core.TextField{Name: "ship_date", Max: 10, Pattern: isoDatePattern},
			&core.TextField{Name: "ship_via", Max: longTextMax},
			&core.TextField{Name: "fob", Max: longTextMax},
			&core.TextField{Name: "tracking_no", Max: longTextMax},
		} {
			if col.Fields.GetByName(field.GetName()) == nil {
				col.Fields.Add(field)
				changed = true
			}
		}
		if !changed {
			return nil
		}
		return txApp.Save(col)
	}, func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("sales_orders")
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		for _, name := range salesOrderShippingFields {
			col.Fields.RemoveByName(name)
		}
		return txApp.Save(col)
	})
}
