package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Laravel's item categories are a small hierarchy: a category may sit under a
// parent category and may be deactivated while keeping its items.
func init() {
	m.Register(func(app core.App) error {
		categories, err := app.FindCollectionByNameOrId("item_categories")
		if err != nil {
			return err
		}
		if categories.Fields.GetByName("parent") == nil {
			categories.Fields.Add(&core.RelationField{
				Name:          "parent",
				CollectionId:  categories.Id,
				MaxSelect:     1,
				CascadeDelete: false,
			})
		}
		if categories.Fields.GetByName("is_active") == nil {
			categories.Fields.Add(&core.BoolField{Name: "is_active"})
		}
		if err := app.Save(categories); err != nil {
			return err
		}
		if _, err = app.DB().NewQuery(`UPDATE item_categories SET is_active = TRUE WHERE is_active = FALSE`).Execute(); err != nil {
			return err
		}
		locks, err := app.FindCollectionByNameOrId("edit_locks")
		if err != nil {
			return err
		}
		if field, ok := locks.Fields.GetByName("resource").(*core.SelectField); ok && !slices.Contains(field.Values, "item_categories") {
			field.Values = append(field.Values, "item_categories")
			if err := app.Save(locks); err != nil {
				return err
			}
		}
		return nil
	}, func(app core.App) error {
		if _, err := app.DB().NewQuery(`DELETE FROM edit_locks WHERE resource = 'item_categories'`).Execute(); err != nil {
			return err
		}
		locks, err := app.FindCollectionByNameOrId("edit_locks")
		if err != nil {
			return err
		}
		if field, ok := locks.Fields.GetByName("resource").(*core.SelectField); ok {
			field.Values = slices.DeleteFunc(field.Values, func(value string) bool { return value == "item_categories" })
			if err := app.Save(locks); err != nil {
				return err
			}
		}
		categories, err := app.FindCollectionByNameOrId("item_categories")
		if err != nil {
			return err
		}
		categories.Fields.RemoveByName("parent")
		categories.Fields.RemoveByName("is_active")
		return app.Save(categories)
	})
}
