package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		return setBackupRequesterRequired(app, false)
	}, func(app core.App) error {
		return setBackupRequesterRequired(app, true)
	})
}

func setBackupRequesterRequired(app core.App, required bool) error {
	col, err := app.FindCollectionByNameOrId("ll_backup_operations")
	if err != nil {
		return err
	}
	// Export records survive account deletion. Self-deletion checks restore
	// requester references separately, where Laravel uses restrictOnDelete.
	col.Fields.GetByName("requester").(*core.RelationField).Required = required
	return app.Save(col)
}
