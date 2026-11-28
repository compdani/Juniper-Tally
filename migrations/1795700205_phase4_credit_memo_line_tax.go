package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(txApp core.App) error {
		items, err := txApp.FindCollectionByNameOrId("items")
		if err != nil {
			return fmt.Errorf("find items collection: %w", err)
		}
		taxCodes, err := txApp.FindCollectionByNameOrId("tax_codes")
		if err != nil {
			return fmt.Errorf("find tax_codes collection: %w", err)
		}
		// Invoice lines already store item and tax codes. Credit memo lines
		// need the same columns so a memo can name an item and post each tax
		// to its agency.
		if err := addLineItemAndTax(txApp, "credit_memo_lines", items.Id, taxCodes.Id, true); err != nil {
			return err
		}
		return nil
	}, func(txApp core.App) error {
		return dropLineItemAndTax(txApp, "credit_memo_lines", true)
	})
}
