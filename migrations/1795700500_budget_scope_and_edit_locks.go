package migrations

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// budgetScopeResource adds Laravel's optional class/location scope to budgets
// and registers the budget edit lease. The scope narrows the actuals a
// budget-vs-actual report compares against, so it lives on the budget header
// rather than its lines.
var budgetScopeResource = "budgets"

func init() {
	m.Register(func(txApp core.App) error {
		budgets, err := txApp.FindCollectionByNameOrId("budgets")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("find budgets collection: %w", err)
		}
		classes, err := txApp.FindCollectionByNameOrId("classifications")
		if err != nil {
			return fmt.Errorf("find classifications collection: %w", err)
		}
		locations, err := txApp.FindCollectionByNameOrId("locations")
		if err != nil {
			return fmt.Errorf("find locations collection: %w", err)
		}
		changed := false
		for _, field := range []*core.RelationField{
			singleRelation("class", classes.Id, false),
			singleRelation("location", locations.Id, false),
		} {
			if budgets.Fields.GetByName(field.Name) == nil {
				budgets.Fields.Add(field)
				changed = true
			}
		}
		if changed {
			if err := txApp.Save(budgets); err != nil {
				return fmt.Errorf("add budget scope fields: %w", err)
			}
		}
		return appendBudgetEditLockResource(txApp)
	}, func(txApp core.App) error {
		if err := deleteEditLocksForResource(txApp, budgetScopeResource); err != nil {
			return err
		}
		if err := dropEditLockResources(txApp, []string{budgetScopeResource}); err != nil {
			return err
		}
		budgets, err := txApp.FindCollectionByNameOrId("budgets")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("find budgets collection: %w", err)
		}
		changed := false
		for _, name := range []string{"class", "location"} {
			if budgets.Fields.GetByName(name) != nil {
				budgets.Fields.RemoveByName(name)
				changed = true
			}
		}
		if changed {
			if err := txApp.Save(budgets); err != nil {
				return fmt.Errorf("drop budget scope fields: %w", err)
			}
		}
		return nil
	})
}

func appendBudgetEditLockResource(txApp core.App) error {
	current, err := editLockResourceValues(txApp)
	if err != nil {
		return err
	}
	if slices.Contains(current, budgetScopeResource) {
		return nil
	}
	return setEditLockResources(txApp, append(slices.Clone(current), budgetScopeResource))
}
