package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		return setQuickBooksUploadLimit(app, 100<<20)
	}, func(app core.App) error {
		var oversized bool
		err := app.DB().NewQuery("SELECT EXISTS(SELECT 1 FROM ll_quickbooks_uploads WHERE size_bytes > 52428800)").Row(&oversized)
		if err != nil {
			return err
		}
		if oversized {
			return fmt.Errorf("remove staged QuickBooks files larger than 50 MiB before reverting")
		}
		return setQuickBooksUploadLimit(app, quickBooksUploadMaxBytes)
	})
}

func setQuickBooksUploadLimit(app core.App, size int64) error {
	col, err := app.FindCollectionByNameOrId("ll_quickbooks_uploads")
	if err != nil {
		return err
	}
	col.Fields.GetByName("file").(*core.FileField).MaxSize = size
	col.Fields.GetByName("size_bytes").(*core.NumberField).Max = numberLimit(float64(size))
	return app.Save(col)
}
