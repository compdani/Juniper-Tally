package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// bankStatementOriginalMaxBytes matches config/banking.php max_kilobytes (20 MiB)
// and bankstatement.DefaultMaxBytes.
const bankStatementOriginalMaxBytes = 20 * 1024 * 1024

func init() {
	m.Register(func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("bank_statement_imports")
		if err != nil {
			return err
		}
		// Protected: PocketBase never serves this field from /api/files. The
		// original bytes are reachable only through the tenant-authorized
		// protected-files route, so remapping and audits use the upload as sent
		// without exposing it publicly.
		col.Fields.Add(&core.FileField{
			Name:      "file",
			MaxSelect: 1,
			MaxSize:   bankStatementOriginalMaxBytes,
			Protected: true,
		})
		return app.Save(col)
	}, func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("bank_statement_imports")
		if err != nil {
			return err
		}
		col.Fields.RemoveByName("file")
		return app.Save(col)
	})
}
