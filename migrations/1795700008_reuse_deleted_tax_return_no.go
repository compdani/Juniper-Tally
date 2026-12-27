package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// A deleted voided tax return stays in the table for its journal entries, so
// its number must be free for the return that replaces it.
func init() {
	const name = "idx_tax_returns_company_number"
	setIndex := func(app core.App, where string) error {
		returns, err := app.FindCollectionByNameOrId("tax_returns")
		if err != nil {
			return err
		}
		returns.RemoveIndex(name)
		returns.AddIndex(name, true, "company, tax_return_no", where)
		return app.Save(returns)
	}
	m.Register(func(app core.App) error {
		return setIndex(app, "tax_return_no != '' AND deleted_at = ''")
	}, func(app core.App) error {
		return setIndex(app, "tax_return_no != ''")
	})
}
