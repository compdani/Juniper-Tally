package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// phase4AssetEditLockResources are appended to edit_locks.resource. Assets are
// last so the select stays aligned with the tail of
// internal/editlock.SupportedResources, after migration 0031's banking and item
// values.
var phase4AssetEditLockResources = []string{
	"assets",
}

func init() {
	m.Register(func(txApp core.App) error {
		// Appending leaves every earlier lease row, including accounts, journals,
		// asset categories, contacts, deposits, cheques, and items, in place.
		current, err := editLockResourceValues(txApp)
		if err != nil {
			return err
		}
		next := append([]string(nil), current...)
		changed := false
		for _, resource := range phase4AssetEditLockResources {
			if slices.Contains(next, resource) {
				continue
			}
			next = append(next, resource)
			changed = true
		}
		if !changed {
			return nil
		}
		return setEditLockResources(txApp, next)
	}, func(txApp core.App) error {
		// Only asset leases leave. Every earlier account, journal, asset
		// category, contact, deposit, cheque, and item lease stays.
		for _, resource := range phase4AssetEditLockResources {
			if err := deleteEditLocksForResource(txApp, resource); err != nil {
				return err
			}
		}
		current, err := editLockResourceValues(txApp)
		if err != nil {
			return err
		}
		drop := map[string]bool{}
		for _, resource := range phase4AssetEditLockResources {
			drop[resource] = true
		}
		next := make([]string, 0, len(current))
		for _, value := range current {
			if !drop[value] {
				next = append(next, value)
			}
		}
		return setEditLockResources(txApp, next)
	})
}
