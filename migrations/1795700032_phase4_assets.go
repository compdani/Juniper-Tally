package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// phase4AssetRESTStatuses extends the native asset status select with the
// Laravel AssetStatus values the v1 resource accepts. The native ledger still
// writes active, fully_depreciated, and disposed, so those stay selectable.
var phase4AssetRESTStatuses = []string{
	"active",
	"fully_depreciated",
	"disposed",
	"in-service",
	"sold",
	"lost",
}

var phase4AssetPhase5Statuses = []string{
	"active",
	"fully_depreciated",
	"disposed",
}

var phase4AssetIndexes = []struct {
	name   string
	unique bool
	cols   string
}{
	{"idx_assets_company_status", false, "`company`, `status`"},
	{"idx_assets_company_category", false, "`company`, `asset_category`"},
}

func init() {
	m.Register(func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("assets")
		if err != nil {
			return fmt.Errorf("find assets collection: %w", err)
		}

		// Native columns for the Laravel v1 AssetResource: nullable disposal
		// date/notes, free-form notes, archive flag, and the Laravel max length
		// for serial_number (the phase-5 collection used 120).
		addedIsActive := false
		if col.Fields.GetByName("disposed_at") == nil {
			col.Fields.Add(&core.TextField{Name: "disposed_at", Max: 10, Pattern: isoDatePattern})
		}
		if col.Fields.GetByName("disposal_notes") == nil {
			col.Fields.Add(&core.TextField{Name: "disposal_notes", Max: longTextMax})
		}
		if col.Fields.GetByName("notes") == nil {
			col.Fields.Add(&core.TextField{Name: "notes", Max: longTextMax})
		}
		if col.Fields.GetByName("is_active") == nil {
			col.Fields.Add(&core.BoolField{Name: "is_active"})
			addedIsActive = true
		}
		serial, ok := col.Fields.GetByName("serial_number").(*core.TextField)
		if !ok {
			return fmt.Errorf("assets.serial_number is not a text field")
		}
		serial.Max = 255

		status, ok := col.Fields.GetByName("status").(*core.SelectField)
		if !ok {
			return fmt.Errorf("assets.status is not a select field")
		}
		status.Values = append([]string(nil), phase4AssetRESTStatuses...)

		for _, idx := range phase4AssetIndexes {
			if !collectionIndexContains(col, idx.name) {
				col.AddIndex(idx.name, idx.unique, idx.cols, "")
			}
		}
		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("add fixed asset v1 fields: %w", err)
		}

		// Laravel's assets.is_active defaults to true and every row written
		// before this column existed was active. Only backfill when the column
		// is new so a future repeat never re-activates an archived asset.
		if addedIsActive {
			if _, err := txApp.DB().NewQuery("UPDATE assets SET is_active = 1").Execute(); err != nil {
				return fmt.Errorf("backfill assets.is_active: %w", err)
			}
		}
		if _, err := txApp.DB().NewQuery(`
			UPDATE assets
			SET disposed_at = COALESCE(disposed_at, ''),
			    disposal_notes = COALESCE(disposal_notes, ''),
			    notes = COALESCE(notes, '')
		`).Execute(); err != nil {
			return fmt.Errorf("backfill asset text defaults: %w", err)
		}
		return nil
	}, func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("assets")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("find assets collection: %w", err)
		}
		for _, idx := range phase4AssetIndexes {
			col.RemoveIndex(idx.name)
		}
		col.Fields.RemoveByName("disposed_at")
		col.Fields.RemoveByName("disposal_notes")
		col.Fields.RemoveByName("notes")
		col.Fields.RemoveByName("is_active")
		if serial, ok := col.Fields.GetByName("serial_number").(*core.TextField); ok {
			serial.Max = 120
		}
		if status, ok := col.Fields.GetByName("status").(*core.SelectField); ok {
			status.Values = append([]string(nil), phase4AssetPhase5Statuses...)
		}
		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("remove fixed asset v1 fields: %w", err)
		}
		return nil
	})
}
