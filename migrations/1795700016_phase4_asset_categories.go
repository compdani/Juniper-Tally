package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("asset_categories")
		if err != nil {
			return fmt.Errorf("find asset_categories collection: %w", err)
		}

		// Native columns for the Laravel v1 resource: nullable description,
		// is_active (default true in PHP), and soft deletion. BoolField's column
		// default is false, so existing rows are backfilled to active below.
		// public_id and asset_categories.public_id are left untouched so API
		// creates and QuickBooks imports keep one sequence.
		if col.Fields.GetByName("description") == nil {
			col.Fields.Add(&core.TextField{Name: "description", Max: longTextMax})
		}
		if col.Fields.GetByName("is_active") == nil {
			col.Fields.Add(&core.BoolField{Name: "is_active"})
		}
		if col.Fields.GetByName("deleted_at") == nil {
			col.Fields.Add(&core.DateField{Name: "deleted_at"})
		}
		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("add asset category description, is_active, and deleted_at: %w", err)
		}

		// Every category stored before this column existed was active and not
		// deleted. Backfill before the live-name unique index so imported rows
		// stay visible and keep their public ids.
		if _, err := txApp.DB().NewQuery(`
			UPDATE asset_categories
			SET description = COALESCE(description, ''),
			    is_active = 1,
			    deleted_at = COALESCE(deleted_at, '')
		`).Execute(); err != nil {
			return fmt.Errorf("backfill asset category defaults: %w", err)
		}

		var duplicates int
		if err := txApp.DB().NewQuery(`
			SELECT COUNT(*) FROM (
				SELECT 1
				FROM asset_categories
				WHERE deleted_at = ''
				GROUP BY company, name
				HAVING COUNT(*) > 1
			) AS duplicate_names
		`).Row(&duplicates); err != nil {
			return fmt.Errorf("count duplicate live asset category names: %w", err)
		}
		if duplicates > 0 {
			return fmt.Errorf("asset_categories has %d duplicate live company/name pairs", duplicates)
		}

		col, err = txApp.FindCollectionByNameOrId("asset_categories")
		if err != nil {
			return fmt.Errorf("reload asset_categories collection: %w", err)
		}
		// Laravel's API uniqueness ignores soft-deleted names. The table unique
		// on (company_id, name) includes trashed rows and can reject a recreate
		// the validator allows; this partial index matches the validator.
		col.AddIndex("idx_asset_categories_live_company_name", true, "`company`, `name`", "`deleted_at` = ''")
		col.AddIndex("idx_asset_categories_company_active", false, "`company`, `is_active`", "")
		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("add asset category live-name and active indexes: %w", err)
		}
		return nil
	}, func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("asset_categories")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		col.RemoveIndex("idx_asset_categories_live_company_name")
		col.RemoveIndex("idx_asset_categories_company_active")
		col.Fields.RemoveByName("description")
		col.Fields.RemoveByName("is_active")
		col.Fields.RemoveByName("deleted_at")
		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("remove asset category description, is_active, and deleted_at: %w", err)
		}
		return nil
	})
}
