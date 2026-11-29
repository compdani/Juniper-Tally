package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// personalAndProfileFields mirrors Laravel's users.current_company_id,
// users.calculator_mode, users.escape_goes_back and companies.industry. The
// appearance screen saves the two user preferences, the company switcher
// remembers the last opened company, and the setup wizard stores the chosen
// industry. (companies.tax_number already exists from 1795700749.)
var personalAndProfileFields = []struct {
	collection string
	field      core.Field
}{
	{"users", &core.RelationField{Name: "current_company", MaxSelect: 1}},
	{"users", &core.SelectField{Name: "calculator_mode", Values: []string{"standard", "adding_machine"}, MaxSelect: 1}},
	// Select rather than Bool: Laravel defaults the column to true, and an
	// empty select distinguishes "never set" (true) from an explicit "false".
	{"users", &core.SelectField{Name: "escape_goes_back", Values: []string{"true", "false"}, MaxSelect: 1}},
	{"companies", &core.TextField{Name: "industry", Max: 40}},
}

func init() {
	m.Register(func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		users, err := txApp.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		// The relation needs the target collection id when the field is created.
		if rel, ok := personalAndProfileFields[0].field.(*core.RelationField); ok && users.Fields.GetByName(rel.Name) == nil {
			rel.CollectionId = companies.Id
		}

		targets := map[string]*core.Collection{"users": users, "companies": companies}
		changed := map[string]bool{}
		for _, entry := range personalAndProfileFields {
			col := targets[entry.collection]
			if col.Fields.GetByName(entry.field.GetName()) != nil {
				continue
			}
			col.Fields.Add(entry.field)
			changed[entry.collection] = true
		}
		if changed["users"] {
			users.AddIndex("idx_users_current_company", false, "`current_company`", "")
			if err := txApp.Save(users); err != nil {
				return err
			}
			// New fields start empty. Laravel's column defaults are
			// standard and true, so backfill every existing account.
			_, err = txApp.DB().NewQuery(`UPDATE users SET
				calculator_mode = 'standard',
				escape_goes_back = 'true'`).Execute()
			if err != nil {
				return err
			}
		}
		if changed["companies"] {
			if err := txApp.Save(companies); err != nil {
				return err
			}
		}
		return nil
	}, func(txApp core.App) error {
		for _, name := range []string{"current_company", "calculator_mode", "escape_goes_back"} {
			users, err := txApp.FindCollectionByNameOrId("users")
			if err != nil {
				return err
			}
			if users.Fields.GetByName(name) == nil {
				continue
			}
			if name == "current_company" {
				users.RemoveIndex("idx_users_current_company")
			}
			users.Fields.RemoveByName(name)
			if err := txApp.Save(users); err != nil {
				return err
			}
		}
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		if companies.Fields.GetByName("industry") != nil {
			companies.Fields.RemoveByName("industry")
			if err := txApp.Save(companies); err != nil {
				return err
			}
		}
		return nil
	})
}
