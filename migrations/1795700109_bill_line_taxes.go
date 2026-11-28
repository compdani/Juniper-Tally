package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		return changeBillLineTaxFields(app, true)
	}, func(app core.App) error {
		return changeBillLineTaxFields(app, false)
	})
}

func changeBillLineTaxFields(app core.App, add bool) error {
	codes, err := app.FindCollectionByNameOrId("tax_codes")
	if err != nil {
		return err
	}
	agencies, err := app.FindCollectionByNameOrId("tax_agencies")
	if err != nil {
		return err
	}
	lines, err := app.FindCollectionByNameOrId("bill_lines")
	if err != nil {
		return err
	}
	journalLines, err := app.FindCollectionByNameOrId("journal_lines")
	if err != nil {
		return err
	}
	if add {
		lines.Fields.Add(singleRelation("tax_code", codes.Id, false), singleRelation("secondary_tax_code", codes.Id, false),
			centsField("secondary_tax_cents", false))
		journalLines.Fields.Add(singleRelation("tax_agency", agencies.Id, false))
	} else {
		for _, field := range []string{"tax_code", "secondary_tax_code", "secondary_tax_cents"} {
			lines.Fields.RemoveByName(field)
		}
		journalLines.Fields.RemoveByName("tax_agency")
	}
	if err := app.Save(lines); err != nil {
		return err
	}
	return app.Save(journalLines)
}
