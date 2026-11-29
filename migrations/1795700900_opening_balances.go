package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

var openingDocumentCollections = []string{"credit_memos", "cheques", "deposits"}

func init() {
	m.Register(func(app core.App) error {
		relations := make(map[string]string)
		for _, name := range []string{"companies", "accounts", "journal_entries", "users"} {
			collection, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			relations[name] = collection.Id
		}
		states := core.NewBaseCollection("opening_balance_states")
		states.Fields.Add(
			singleRelation("company", relations["companies"], true),
			&core.TextField{Name: "as_of_date", Required: true, Max: 10, Pattern: isoDatePattern},
			&core.SelectField{Name: "status", Required: true, MaxSelect: 1, Values: []string{"active", "finalized"}},
			singleRelation("journal_entry", relations["journal_entries"], false),
			&core.DateField{Name: "applied_at"},
			&core.TextField{Name: "apply_error", Max: 500},
			singleRelation("created_by_user", relations["users"], false),
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		states.AddIndex("idx_opening_balance_states_company", true, "company", "")
		if err := app.Save(states); err != nil {
			return err
		}
		journals, err := app.FindCollectionByNameOrId("journal_entries")
		if err != nil {
			return err
		}
		journals.Fields.Add(singleRelation("opening_balance_state", states.Id, false))
		if err := app.Save(journals); err != nil {
			return err
		}
		rows := core.NewBaseCollection("opening_balance_rows")
		rows.Fields.Add(
			singleRelation("company", relations["companies"], true),
			singleRelation("opening_balance_state", states.Id, true),
			singleRelation("account", relations["accounts"], true),
			centsField("debit_cents", false),
			centsField("credit_cents", false),
			singleRelation("updated_by_user", relations["users"], false),
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		rows.AddIndex("idx_opening_balance_rows_state_account", true, "opening_balance_state, account", "")
		rows.AddIndex("idx_opening_balance_rows_company", false, "company", "")
		if err := app.Save(rows); err != nil {
			return err
		}
		for _, name := range openingDocumentCollections {
			collection, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			collection.Fields.Add(&core.BoolField{Name: "is_opening_balance"})
			if err := app.Save(collection); err != nil {
				return err
			}
		}
		return nil
	}, func(app core.App) error {
		for _, name := range openingDocumentCollections {
			collection, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			collection.Fields.RemoveByName("is_opening_balance")
			if err := app.Save(collection); err != nil {
				return err
			}
		}
		journals, err := app.FindCollectionByNameOrId("journal_entries")
		if err != nil {
			return err
		}
		journals.Fields.RemoveByName("opening_balance_state")
		if err := app.Save(journals); err != nil {
			return err
		}
		for _, name := range []string{"opening_balance_rows", "opening_balance_states"} {
			collection, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			if err := app.Delete(collection); err != nil {
				return err
			}
		}
		return nil
	})
}
