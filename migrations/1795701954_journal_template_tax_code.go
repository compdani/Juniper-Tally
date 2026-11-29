package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// 1795701954 stores the tax code on journal-entry template lines.
func init() {
	m.Register(func(app core.App) error {
		taxCodes, err := app.FindCollectionByNameOrId("tax_codes")
		if err != nil {
			return err
		}
		templateLines, err := app.FindCollectionByNameOrId("journal_entry_template_lines")
		if err != nil {
			return err
		}
		if templateLines.Fields.GetByName("tax_code") == nil {
			templateLines.Fields.Add(singleRelation("tax_code", taxCodes.Id, false))
			if err := app.Save(templateLines); err != nil {
				return err
			}
		}
		return nil
	}, func(app core.App) error {
		if templateLines, err := app.FindCollectionByNameOrId("journal_entry_template_lines"); err == nil {
			templateLines.Fields.RemoveByName("tax_code")
			if err := app.Save(templateLines); err != nil {
				return err
			}
		}
		return nil
	})
}
