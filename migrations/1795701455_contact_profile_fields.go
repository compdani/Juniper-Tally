package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Contact profile fields Laravel stores on contacts but the port's directory
// did not yet expose: the person's job title and mobile, the customer payment
// defaults (preferred method, credit limit, document locale), the nested
// customer parent, and the vendor account number field that already existed.
func init() {
	m.Register(func(app core.App) error {
		contacts, err := app.FindCollectionByNameOrId("contacts")
		if err != nil {
			return err
		}
		payments, err := app.FindCollectionByNameOrId("payment_methods")
		if err != nil {
			return err
		}
		for _, field := range []core.Field{
			&core.TextField{Name: "job_title", Max: 255},
			&core.TextField{Name: "mobile", Max: 50},
			&core.TextField{Name: "locale", Max: 8},
			&core.NumberField{Name: "credit_limit_cents", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(maxSafeNumber)},
			singleRelation("preferred_payment_method", payments.Id, false),
		} {
			if contacts.Fields.GetByName(field.GetName()) == nil {
				contacts.Fields.Add(field)
			}
		}
		if contacts.Fields.GetByName("parent") == nil {
			// Self relation; added after the collection exists so the id is stable.
			parent := singleRelation("parent", contacts.Id, false)
			parent.CascadeDelete = false
			contacts.Fields.Add(parent)
			contacts.AddIndex("idx_contacts_company_parent", false, "`company`, `parent`", "`parent` != ''")
		}
		return app.Save(contacts)
	}, func(app core.App) error {
		contacts, err := app.FindCollectionByNameOrId("contacts")
		if err != nil {
			return err
		}
		contacts.Fields.RemoveByName("job_title")
		contacts.Fields.RemoveByName("mobile")
		contacts.Fields.RemoveByName("locale")
		contacts.Fields.RemoveByName("credit_limit_cents")
		contacts.Fields.RemoveByName("preferred_payment_method")
		contacts.Fields.RemoveByName("parent")
		contacts.RemoveIndex("idx_contacts_company_parent")
		return app.Save(contacts)
	})
}
