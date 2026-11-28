package migrations

import (
	"database/sql"
	"errors"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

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

		// Native access rules intentionally remain locked.
		col := core.NewBaseCollection("company_api_keys")
		col.Fields.Add(
			singleRelation("company", companies.Id, true),
			singleRelation("created_by", users.Id, false),
			&core.TextField{Name: "label", Required: true, Max: 80},
			&core.TextField{Name: "token_hash", Required: true, Hidden: true, Pattern: "^[a-f0-9]{64}$"},
			&core.TextField{Name: "last_four", Required: true, Pattern: "^[A-Za-z0-9_-]{4}$"},
			&core.JSONField{Name: "abilities", Required: true, MaxSize: 4096},
			&core.DateField{Name: "expires_at"},
			&core.DateField{Name: "revoked_at"},
			&core.DateField{Name: "last_used_at"},
			&core.AutodateField{Name: "created", OnCreate: true},
		)
		col.AddIndex("idx_company_api_keys_hash", true, "`token_hash`", "")
		col.AddIndex("idx_company_api_keys_company", false, "`company`, `created`", "")
		return txApp.Save(col)
	}, func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("company_api_keys")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return txApp.Delete(col)
	})
}
