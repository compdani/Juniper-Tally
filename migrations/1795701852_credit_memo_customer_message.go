package migrations

import (
	"database/sql"
	"errors"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("credit_memos")
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		if col.Fields.GetByName("customer_message") != nil {
			return nil
		}
		col.Fields.Add(&core.TextField{Name: "customer_message", Max: longTextMax})
		return txApp.Save(col)
	}, func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("credit_memos")
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		col.Fields.RemoveByName("customer_message")
		return txApp.Save(col)
	})
}
