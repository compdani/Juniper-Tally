package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// phase4ItemDefaultRelations are the two nullable v1 default-tax pointers.
// Laravel's items table has both foreign keys with nullOnDelete, so a deleted
// tax code clears the pointer and leaves the item in place.
var phase4ItemDefaultRelations = []struct {
	field string
	index string
}{
	{"default_tax_code", "idx_items_company_default_tax_code"},
	{"default_secondary_tax_code", "idx_items_company_default_secondary_tax_code"},
}

func init() {
	m.Register(func(txApp core.App) error {
		items, err := txApp.FindCollectionByNameOrId("items")
		if err != nil {
			return fmt.Errorf("find items collection: %w", err)
		}
		taxCodes, err := txApp.FindCollectionByNameOrId("tax_codes")
		if err != nil {
			return fmt.Errorf("find tax_codes collection: %w", err)
		}
		for _, rel := range phase4ItemDefaultRelations {
			if items.Fields.GetByName(rel.field) == nil {
				items.Fields.Add(singleRelation(rel.field, taxCodes.Id, false))
			}
			if !collectionIndexContains(items, rel.index) {
				items.AddIndex(rel.index, false, "`company`, `"+rel.field+"`", "`"+rel.field+"` != ''")
			}
		}
		if err := txApp.Save(items); err != nil {
			return fmt.Errorf("add item v1 default tax fields: %w", err)
		}
		return nil
	}, func(txApp core.App) error {
		items, err := txApp.FindCollectionByNameOrId("items")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("find items collection: %w", err)
		}
		for _, rel := range phase4ItemDefaultRelations {
			items.RemoveIndex(rel.index)
			items.Fields.RemoveByName(rel.field)
		}
		if err := txApp.Save(items); err != nil {
			return fmt.Errorf("drop item v1 default tax fields: %w", err)
		}
		return nil
	})
}
