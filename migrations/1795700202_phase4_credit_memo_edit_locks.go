package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// phase4CreditMemoEditLockResources are appended to edit_locks.resource.
// Credit memos follow the invoice value from migration 0201 so the select
// stays aligned with the tail of internal/editlock.SupportedResources.
// Down removes only credit-memo leases.
var phase4CreditMemoEditLockResources = []string{
	"credit_memos",
}

func init() {
	m.Register(func(txApp core.App) error {
		current, err := editLockResourceValues(txApp)
		if err != nil {
			return err
		}
		next := append([]string(nil), current...)
		changed := false
		for _, resource := range phase4CreditMemoEditLockResources {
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
		for _, resource := range phase4CreditMemoEditLockResources {
			if err := deleteEditLocksForResource(txApp, resource); err != nil {
				return err
			}
		}
		current, err := editLockResourceValues(txApp)
		if err != nil {
			return err
		}
		drop := map[string]bool{}
		for _, resource := range phase4CreditMemoEditLockResources {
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
