package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Other names are QuickBooks-style one-time payees: contacts flagged
// is_other_name instead of a directory role. Laravel keeps them in contacts.
func init() {
	m.Register(func(app core.App) error {
		contacts, err := app.FindCollectionByNameOrId("contacts")
		if err != nil {
			return err
		}
		if contacts.Fields.GetByName("is_other_name") == nil {
			contacts.Fields.Add(&core.BoolField{Name: "is_other_name"})
			if err := app.Save(contacts); err != nil {
				return err
			}
		}
		return nil
	}, func(app core.App) error {
		contacts, err := app.FindCollectionByNameOrId("contacts")
		if err != nil {
			return err
		}
		contacts.Fields.RemoveByName("is_other_name")
		return app.Save(contacts)
	})
}
