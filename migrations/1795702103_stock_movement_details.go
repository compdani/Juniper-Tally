package migrations

import (
	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("stock_movements")
		if err != nil {
			return err
		}
		journal, err := app.FindCollectionByNameOrId("journal_entries")
		if err != nil {
			return err
		}
		col.Fields.Add(
			&core.RelationField{Name: "journal_entry", CollectionId: journal.Id, MaxSelect: 1},
			&core.TextField{Name: "notes", Max: 16000},
			&core.TextField{Name: "source_line_id", Max: 64},
		)
		if err := app.Save(col); err != nil {
			return err
		}
		for _, source := range []struct{ kind, table, notes string }{
			{"bill", "bills", "'Bill ' || d.bill_no"},
			{"invoice", "invoices", "'Invoice ' || d.invoice_no"},
			{"sales_receipt", "sales_receipts", "'Sales receipt ' || d.sales_receipt_no"},
			{"credit_memo", "credit_memos", "'Credit memo ' || d.credit_memo_no"},
			{"stock_adjustment", "stock_adjustments", "d.notes"},
		} {
			adjustmentNumber := "''"
			if source.kind == "stock_adjustment" {
				adjustmentNumber = "d.adjustment_no"
			}
			_, err := app.DB().NewQuery(`UPDATE stock_movements AS m
				SET journal_entry = COALESCE(j.id, ''), notes = CASE WHEN m.movement_type = 'void_reversal' THEN
					CASE WHEN m.source_kind = 'stock_adjustment' THEN 'Void of adjustment ' || ` + adjustmentNumber + `
						ELSE 'Reversal of movement ' || CAST(original.public_id AS INTEGER) END
					ELSE ` + source.notes + ` END
				FROM ` + source.table + ` AS d
				LEFT JOIN journal_entries j ON j.id = d.journal_entry AND j.company = d.company
				LEFT JOIN stock_movements original ON original.company = d.company AND original.source_kind = {:kind}
				WHERE m.company = d.company AND m.source_kind = {:kind} AND m.source_id = d.id
					AND original.id = m.reversal_of_movement`).
				Bind(dbx.Params{"kind": source.kind}).Execute()
			if err != nil {
				return err
			}
			_, err = app.DB().NewQuery(`UPDATE stock_movements AS m
				SET journal_entry = COALESCE(j.id, ''), notes = ` + source.notes + `
				FROM ` + source.table + ` AS d
				LEFT JOIN journal_entries j ON j.id = d.journal_entry AND j.company = d.company
				WHERE m.company = d.company AND m.source_kind = {:kind} AND m.source_id = d.id
					AND m.movement_type != 'void_reversal'`).
				Bind(dbx.Params{"kind": source.kind}).Execute()
			if err != nil {
				return err
			}
		}
		return nil
	}, func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("stock_movements")
		if err != nil {
			return err
		}
		for _, field := range []string{"journal_entry", "notes", "source_line_id"} {
			col.Fields.RemoveByName(field)
		}
		return app.Save(col)
	})
}
