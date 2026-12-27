package migrations

import (
	"fmt"
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// An undone statement import stays on the list, with its file, as "undone".
func init() {
	setStatuses := func(app core.App, change func([]string) []string) error {
		imports, err := app.FindCollectionByNameOrId("bank_statement_imports")
		if err != nil {
			return err
		}
		status, ok := imports.Fields.GetByName("status").(*core.SelectField)
		if !ok {
			return fmt.Errorf("bank_statement_imports.status is not a select field")
		}
		status.Values = change(status.Values)
		return app.Save(imports)
	}
	m.Register(func(app core.App) error {
		return setStatuses(app, func(values []string) []string {
			if slices.Contains(values, "undone") {
				return values
			}
			return append(values, "undone")
		})
	}, func(app core.App) error {
		return setStatuses(app, func(values []string) []string {
			return slices.DeleteFunc(values, func(value string) bool { return value == "undone" })
		})
	})
}
