package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// phase4BankingItemEditLockResources are appended to edit_locks.resource.
// Keep the order aligned with the tail of internal/editlock.SupportedResources.
var phase4BankingItemEditLockResources = []string{
	"deposits",
	"cheques",
	"items",
}

func init() {
	m.Register(func(txApp core.App) error {
		// Appending leaves every earlier lease row, including contacts, in place.
		current, err := editLockResourceValues(txApp)
		if err != nil {
			return err
		}
		next := append([]string(nil), current...)
		changed := false
		for _, resource := range phase4BankingItemEditLockResources {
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
		// Only deposit, cheque, and item leases leave. Contact leases and every
		// earlier account, journal, asset category, and master-data lease stay.
		for _, resource := range phase4BankingItemEditLockResources {
			if err := deleteEditLocksForResource(txApp, resource); err != nil {
				return err
			}
		}
		current, err := editLockResourceValues(txApp)
		if err != nil {
			return err
		}
		drop := map[string]bool{}
		for _, resource := range phase4BankingItemEditLockResources {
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
