package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

var addedStaffActionResources = []string{"journal_entry_templates", "tax_returns"}

func init() {
	m.Register(func(app core.App) error {
		current, err := editLockResourceValues(app)
		if err != nil {
			return err
		}
		at := slices.Index(current, "expenses")
		return setEditLockResources(app, slices.Insert(slices.Clone(current), at+1, addedStaffActionResources...))
	}, func(app core.App) error {
		current, err := editLockResourceValues(app)
		if err != nil {
			return err
		}
		for _, resource := range addedStaffActionResources {
			if err := deleteEditLocksForResource(app, resource); err != nil {
				return err
			}
		}
		next := slices.DeleteFunc(slices.Clone(current), func(value string) bool {
			return slices.Contains(addedStaffActionResources, value)
		})
		return setEditLockResources(app, next)
	})
}
