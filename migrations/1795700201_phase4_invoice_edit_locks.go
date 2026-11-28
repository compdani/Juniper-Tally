package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// phase4InvoiceEditLockResources are appended to edit_locks.resource.
// Invoices follow the expense value from migration 0037 so the select stays
// aligned with the tail of internal/editlock.SupportedResources.
// Down removes only invoice leases. Expense leases from 0037, and every
// earlier lease, stay in place even if this migration is reversed first.
var phase4InvoiceEditLockResources = []string{
	"invoices",
}

func init() {
	m.Register(func(txApp core.App) error {
		// Appending leaves every earlier lease row, including expenses.
		current, err := editLockResourceValues(txApp)
		if err != nil {
			return err
		}
		next := append([]string(nil), current...)
		changed := false
		for _, resource := range phase4InvoiceEditLockResources {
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
		// Only invoice leases leave. Expenses from migration 0037 and every
		// earlier lease stay.
		for _, resource := range phase4InvoiceEditLockResources {
			if err := deleteEditLocksForResource(txApp, resource); err != nil {
				return err
			}
		}
		current, err := editLockResourceValues(txApp)
		if err != nil {
			return err
		}
		drop := map[string]bool{}
		for _, resource := range phase4InvoiceEditLockResources {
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
