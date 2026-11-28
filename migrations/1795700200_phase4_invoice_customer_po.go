package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(txApp core.App) error {
		invoices, err := txApp.FindCollectionByNameOrId("invoices")
		if err != nil {
			return fmt.Errorf("find invoices collection: %w", err)
		}
		if invoices.Fields.GetByName("customer_po") == nil {
			invoices.Fields.Add(&core.TextField{Name: "customer_po", Max: 100})
		}
		if err := txApp.Save(invoices); err != nil {
			return fmt.Errorf("add invoices.customer_po: %w", err)
		}
		return nil
	}, func(txApp core.App) error {
		invoices, err := txApp.FindCollectionByNameOrId("invoices")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("find invoices collection: %w", err)
		}
		invoices.Fields.RemoveByName("customer_po")
		if err := txApp.Save(invoices); err != nil {
			return fmt.Errorf("drop invoices.customer_po: %w", err)
		}
		return nil
	})
}
