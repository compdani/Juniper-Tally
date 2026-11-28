package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// draftSoftDeleteCollections are the two document tables that lacked the
// deleted_at column the other sub-ledger drafts already carry. Keeping the
// row matches Laravel's SoftDeletes: the document number stays taken and a
// deleted draft is invisible to every reader.
var draftSoftDeleteCollections = []string{"sales_orders", "transfers"}

func init() {
	m.Register(func(app core.App) error {
		for _, name := range draftSoftDeleteCollections {
			col, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return fmt.Errorf("find %s collection: %w", name, err)
			}
			if col.Fields.GetByName("deleted_at") != nil {
				continue
			}
			col.Fields.Add(&core.DateField{Name: "deleted_at"})
			if err := app.Save(col); err != nil {
				return fmt.Errorf("add %s.deleted_at: %w", name, err)
			}
		}
		return nil
	}, func(app core.App) error {
		for _, name := range draftSoftDeleteCollections {
			col, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					continue
				}
				return fmt.Errorf("find %s collection: %w", name, err)
			}
			if col.Fields.GetByName("deleted_at") == nil {
				continue
			}
			col.Fields.RemoveByName("deleted_at")
			if err := app.Save(col); err != nil {
				return fmt.Errorf("remove %s.deleted_at: %w", name, err)
			}
		}
		return nil
	})
}
