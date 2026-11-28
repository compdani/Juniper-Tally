package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		return changeTaxReturnLifecycle(app, true)
	}, func(app core.App) error {
		return changeTaxReturnLifecycle(app, false)
	})
}

func changeTaxReturnLifecycle(app core.App, add bool) error {
	col, err := app.FindCollectionByNameOrId("tax_returns")
	if err != nil {
		return err
	}
	if add {
		col.Fields.Add(
			&core.TextField{Name: "tax_return_no", Max: 40},
			&core.TextField{Name: "filing_reference", Max: 120},
			&core.TextField{Name: "void_reason", Max: 2000},
			&core.DateField{Name: "voided_at"},
			&core.JSONField{Name: "excluded_journal_lines", MaxSize: 1 << 20},
			&core.JSONField{Name: "return_adjustments", MaxSize: 1 << 20},
			&core.JSONField{Name: "return_line_snapshot", MaxSize: 32 << 20},
			&core.JSONField{Name: "return_reconciliation", MaxSize: 1 << 20},
		)
		col.AddIndex("idx_tax_returns_company_number", true, "company, tax_return_no", "tax_return_no != ''")
	} else {
		col.RemoveIndex("idx_tax_returns_company_number")
		for _, field := range []string{"tax_return_no", "filing_reference", "void_reason", "voided_at", "excluded_journal_lines", "return_adjustments", "return_line_snapshot", "return_reconciliation"} {
			col.Fields.RemoveByName(field)
		}
	}
	return app.Save(col)
}
