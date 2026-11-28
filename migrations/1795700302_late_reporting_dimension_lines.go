package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// lateDimensionLineCollections were created by migrations 1795700300 and
// 1795700301, after 1795700210 added the class/location/fund dimension fields.
// The earlier pass skipped collections that did not exist yet, so repeat the
// idempotent field add for those line tables.
var lateDimensionLineCollections = []string{
	"estimate_lines",
	"journal_entry_template_lines",
}

func init() {
	m.Register(func(txApp core.App) error {
		classifications, err := txApp.FindCollectionByNameOrId("classifications")
		if err != nil {
			return fmt.Errorf("find classifications collection: %w", err)
		}
		locations, err := txApp.FindCollectionByNameOrId("locations")
		if err != nil {
			return fmt.Errorf("find locations collection: %w", err)
		}
		funds, err := txApp.FindCollectionByNameOrId("funds")
		if err != nil {
			return fmt.Errorf("find funds collection: %w", err)
		}
		for _, name := range lateDimensionLineCollections {
			col, err := txApp.FindCollectionByNameOrId(name)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			changed := false
			for _, field := range []*core.RelationField{
				singleRelation("class", classifications.Id, false),
				singleRelation("location", locations.Id, false),
				singleRelation("fund", funds.Id, false),
			} {
				if col.Fields.GetByName(field.Name) == nil {
					col.Fields.Add(field)
					changed = true
				}
			}
			if changed {
				if err := txApp.Save(col); err != nil {
					return fmt.Errorf("add dimensions to %s: %w", name, err)
				}
			}
		}
		return nil
	}, func(txApp core.App) error {
		for _, name := range lateDimensionLineCollections {
			col, err := txApp.FindCollectionByNameOrId(name)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			changed := false
			for _, field := range []string{"class", "location", "fund"} {
				if col.Fields.GetByName(field) != nil {
					col.Fields.RemoveByName(field)
					changed = true
				}
			}
			if changed {
				if err := txApp.Save(col); err != nil {
					return fmt.Errorf("remove dimensions from %s: %w", name, err)
				}
			}
		}
		return nil
	})
}
