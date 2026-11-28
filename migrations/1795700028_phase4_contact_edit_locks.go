package migrations

import (
	"fmt"
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(txApp core.App) error {
		// Appending contacts leaves every account, journal, asset category,
		// and 0025 master-data lease row in place.
		current, err := editLockResourceValues(txApp)
		if err != nil {
			return err
		}
		if slices.Contains(current, "contacts") {
			return nil
		}
		return setEditLockResources(txApp, append(current, "contacts"))
	}, func(txApp core.App) error {
		// Only contact leases leave. 0025 master-data leases, and the earlier
		// account, journal, and asset category leases, stay in the select.
		if err := deleteEditLocksForResource(txApp, "contacts"); err != nil {
			return err
		}
		current, err := editLockResourceValues(txApp)
		if err != nil {
			return err
		}
		next := make([]string, 0, len(current))
		for _, value := range current {
			if value != "contacts" {
				next = append(next, value)
			}
		}
		return setEditLockResources(txApp, next)
	})
}

func editLockResourceValues(txApp core.App) ([]string, error) {
	col, err := txApp.FindCollectionByNameOrId("edit_locks")
	if err != nil {
		return nil, err
	}
	field, ok := col.Fields.GetByName("resource").(*core.SelectField)
	if !ok || field == nil {
		return nil, fmt.Errorf("edit_locks.resource is not a select field")
	}
	return append([]string(nil), field.Values...), nil
}
