package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Company details that print on documents.
var companyDetailFields = map[string]int{"legal_name": 255, "tax_number": 50, "phone": 50, "email": 255, "website": 255}

func init() {
	m.Register(func(app core.App) error {
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		for _, name := range []string{"legal_name", "tax_number", "phone", "email", "website"} {
			companies.Fields.Add(&core.TextField{Name: name, Max: companyDetailFields[name]})
		}
		return app.Save(companies)
	}, func(app core.App) error {
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		for name := range companyDetailFields {
			companies.Fields.RemoveByName(name)
		}
		return app.Save(companies)
	})
}
