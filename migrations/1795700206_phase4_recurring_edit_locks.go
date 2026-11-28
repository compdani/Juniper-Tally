package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// addedRecurringEditLockResources keeps the recurring schedule editors on the
// same staff lease as the other document forms. Order matches
// internal/editlock.SupportedResources after its append.
var addedRecurringEditLockResources = []string{"recurring_journal_entries", "recurring_documents"}

func init() {
	m.Register(func(app core.App) error {
		current, err := editLockResourceValues(app)
		if err != nil {
			return err
		}
		next := slices.Clone(current)
		for _, resource := range addedRecurringEditLockResources {
			if !slices.Contains(next, resource) {
				next = append(next, resource)
			}
		}
		return setEditLockResources(app, next)
	}, func(app core.App) error {
		current, err := editLockResourceValues(app)
		if err != nil {
			return err
		}
		for _, resource := range addedRecurringEditLockResources {
			if err := deleteEditLocksForResource(app, resource); err != nil {
				return err
			}
		}
		next := slices.DeleteFunc(slices.Clone(current), func(value string) bool {
			return slices.Contains(addedRecurringEditLockResources, value)
		})
		return setEditLockResources(app, next)
	})
}
