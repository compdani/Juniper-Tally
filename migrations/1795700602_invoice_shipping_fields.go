package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// invoiceShippingFields are Laravel's QuickBooks document-header fields the
// invoice form and PDF print. customer_message already exists (1795700400).
var invoiceShippingFields = []*core.TextField{
	{Name: "ship_date", Max: 10, Pattern: isoDatePattern},
	{Name: "ship_via", Max: 255},
	{Name: "fob", Max: 255},
	{Name: "tracking_no", Max: 255},
}

func init() {
	m.Register(func(txApp core.App) error {
		invoices, err := txApp.FindCollectionByNameOrId("invoices")
		if err != nil {
			return fmt.Errorf("find invoices collection: %w", err)
		}
		changed := false
		for _, field := range invoiceShippingFields {
			if invoices.Fields.GetByName(field.Name) != nil {
				continue
			}
			invoices.Fields.Add(field)
			changed = true
		}
		if changed {
			if err := txApp.Save(invoices); err != nil {
				return fmt.Errorf("add invoice shipping fields: %w", err)
			}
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
		changed := false
		for _, field := range invoiceShippingFields {
			if invoices.Fields.GetByName(field.Name) != nil {
				invoices.Fields.RemoveByName(field.Name)
				changed = true
			}
		}
		if changed {
			if err := txApp.Save(invoices); err != nil {
				return fmt.Errorf("drop invoice shipping fields: %w", err)
			}
		}
		return nil
	})
}
