package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// editLockResources is the Phase 4 allowlist this migration can store.
// Keep it aligned with internal/editlock.SupportedResources: accounts and
// journal_entries are the only current Go records that take a lease.
func init() {
	m.Register(func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return fmt.Errorf("find companies collection: %w", err)
		}
		users, err := txApp.FindCollectionByNameOrId("users")
		if err != nil {
			return fmt.Errorf("find users collection: %w", err)
		}

		// Locked collection: every List/View/Create/Update/Delete rule stays nil.
		// Staff and machine code in internal/editlock check membership itself.
		col := core.NewBaseCollection("edit_locks")
		col.Fields.Add(
			&core.RelationField{
				Name:          "company",
				CollectionId:  companies.Id,
				Required:      true,
				MaxSelect:     1,
				CascadeDelete: true,
			},
			&core.SelectField{
				Name:      "resource",
				Values:    []string{"accounts", "journal_entries"},
				Required:  true,
				MaxSelect: 1,
			},
			&core.TextField{Name: "record_id", Required: true, Max: 64},
			&core.RelationField{
				Name:          "holder",
				CollectionId:  users.Id,
				MaxSelect:     1,
				CascadeDelete: false,
			},
			&core.TextField{Name: "token", Max: 40, Hidden: true},
			&core.TextField{Name: "version", Required: true, Max: 20},
			&core.NumberField{Name: "acquired_at_ms", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(maxSafeNumber)},
			&core.NumberField{Name: "last_active_at_ms", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(maxSafeNumber)},
			&core.NumberField{Name: "expires_at_ms", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(maxSafeNumber)},
			&core.NumberField{Name: "changed_at_ms", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(maxSafeNumber)},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		// One lease row per tenant and record. Empty tokens stay non-unique so a
		// released or machine-touched row can keep its conflict version.
		col.AddIndex("idx_edit_locks_target", true, "`company`, `resource`, `record_id`", "")
		col.AddIndex("idx_edit_locks_token", true, "`token`", "`token` != ''")
		col.AddIndex("idx_edit_locks_expires", false, "`expires_at_ms`", "")
		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("create edit_locks collection: %w", err)
		}
		return nil
	}, func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("edit_locks")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := txApp.Delete(col); err != nil {
			return fmt.Errorf("delete edit_locks collection: %w", err)
		}
		return nil
	})
}
