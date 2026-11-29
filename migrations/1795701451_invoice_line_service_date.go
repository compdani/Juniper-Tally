package migrations

import (
	"database/sql"
	"errors"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Laravel adds a nullable per-line service date to the sales-side line tables
// (invoice, credit memo, sales order, estimate and recurring templates). The
// Go port already stored it on estimates and sales receipts; this closes the
// invoice, credit memo and sales order lines so time billed onto an invoice
// keeps the date worked.
var serviceDateLineCollections = []string{
	"invoice_lines",
	"credit_memo_lines",
	"sales_order_lines",
}

func init() {
	m.Register(addServiceDateLineFields, removeServiceDateLineFields)
}

func addServiceDateLineFields(app core.App) error {
	for _, name := range serviceDateLineCollections {
		col, err := app.FindCollectionByNameOrId(name)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if col.Fields.GetByName("service_date") == nil {
			col.Fields.Add(&core.TextField{Name: "service_date", Max: 10, Pattern: isoDatePattern})
			if err := app.Save(col); err != nil {
				return err
			}
		}
	}
	return nil
}

func removeServiceDateLineFields(app core.App) error {
	for _, name := range serviceDateLineCollections {
		col, err := app.FindCollectionByNameOrId(name)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		col.Fields.RemoveByName("service_date")
		if err := app.Save(col); err != nil {
			return err
		}
	}
	return nil
}
