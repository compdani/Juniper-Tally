package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		return updateDocumentReconciliationFields(app, true)
	}, func(app core.App) error {
		return updateDocumentReconciliationFields(app, false)
	})
}

func updateDocumentReconciliationFields(app core.App, add bool) error {
	for _, name := range []string{"invoices", "bills"} {
		col, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			return err
		}
		if add {
			col.Fields.Add(centsField("reconciled_cents", false))
		} else {
			col.Fields.RemoveByName("reconciled_cents")
		}
		if err := app.Save(col); err != nil {
			return err
		}
	}
	return nil
}
