package migrations

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// phase4AssetCategoryEditLockResources is the edit_locks select after this
// migration. Keep the order aligned with internal/editlock.SupportedResources.
// Migration 0016's asset_categories columns and indexes are not touched.
var phase4AssetCategoryEditLockResources = []string{"accounts", "journal_entries", "asset_categories"}

func init() {
	m.Register(func(txApp core.App) error {
		// Widening the select leaves account and journal lease rows in place.
		return setEditLockResources(txApp, phase4AssetCategoryEditLockResources)
	}, func(txApp core.App) error {
		// Asset-category leases cannot remain once the select no longer allows
		// them. Account and journal leases are left untouched.
		if err := deleteEditLocksForResource(txApp, "asset_categories"); err != nil {
			return err
		}
		return setEditLockResources(txApp, []string{"accounts", "journal_entries"})
	})
}

func setEditLockResources(txApp core.App, values []string) error {
	col, err := txApp.FindCollectionByNameOrId("edit_locks")
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("edit_locks collection is missing")
	}
	if err != nil {
		return fmt.Errorf("find edit_locks collection: %w", err)
	}
	field, ok := col.Fields.GetByName("resource").(*core.SelectField)
	if !ok || field == nil {
		return fmt.Errorf("edit_locks.resource is not a select field")
	}
	if slices.Equal(field.Values, values) {
		return nil
	}
	field.Values = append([]string(nil), values...)
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("update edit_locks resource allowlist: %w", err)
	}
	return nil
}

func deleteEditLocksForResource(txApp core.App, resource string) error {
	if _, err := txApp.FindCollectionByNameOrId("edit_locks"); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("find edit_locks collection: %w", err)
	}
	rows, err := txApp.FindRecordsByFilter("edit_locks", "resource = {:resource}", "", 0, 0, dbx.Params{"resource": resource})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("list %s edit locks: %w", resource, err)
	}
	for _, row := range rows {
		if err := txApp.Delete(row); err != nil {
			return fmt.Errorf("delete %s edit lock: %w", resource, err)
		}
	}
	return nil
}
