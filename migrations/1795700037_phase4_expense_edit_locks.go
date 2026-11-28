package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// phase4ExpenseEditLockResources are appended to edit_locks.resource.
// Expenses are last so the select stays aligned with the tail of
// internal/editlock.SupportedResources, after migration 0033's asset value.
// Down removes only expense leases. Asset leases from 0033, and every earlier
// lease, stay in place even if this migration is reversed first.
var phase4ExpenseEditLockResources = []string{
	"expenses",
}

func init() {
	m.Register(func(txApp core.App) error {
		// Appending leaves every earlier lease row, including accounts, journals,
		// asset categories, contacts, deposits, cheques, items, and assets.
		current, err := editLockResourceValues(txApp)
		if err != nil {
			return err
		}
		next := append([]string(nil), current...)
		changed := false
		for _, resource := range phase4ExpenseEditLockResources {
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
		// Only expense leases leave. Assets from migration 0033 and every
		// earlier account, journal, list, contact, deposit, cheque, and item
		// lease stay.
		for _, resource := range phase4ExpenseEditLockResources {
			if err := deleteEditLocksForResource(txApp, resource); err != nil {
				return err
			}
		}
		current, err := editLockResourceValues(txApp)
		if err != nil {
			return err
		}
		drop := map[string]bool{}
		for _, resource := range phase4ExpenseEditLockResources {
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
