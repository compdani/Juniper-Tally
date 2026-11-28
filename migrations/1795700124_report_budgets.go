package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		company, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		account, err := app.FindCollectionByNameOrId("accounts")
		if err != nil {
			return err
		}
		budgets := core.NewBaseCollection("budgets")
		owner := singleRelation("company", company.Id, true)
		owner.CascadeDelete = true
		budgets.Fields.Add(publicIDField(), owner,
			&core.TextField{Name: "name", Required: true, Max: 255},
			&core.NumberField{Name: "fiscal_year", Required: true, OnlyInt: true, Min: numberLimit(1), Max: numberLimit(9998)},
			&core.TextField{Name: "notes", Max: longTextMax},
			&core.DateField{Name: "deleted_at"},
		)
		budgets.AddIndex("idx_budgets_public_id", true, "public_id", "")
		budgets.AddIndex("idx_budgets_company_year", false, "company, fiscal_year", "")
		if err := app.Save(budgets); err != nil {
			return err
		}
		lines := core.NewBaseCollection("budget_lines")
		budget := singleRelation("budget", budgets.Id, true)
		budget.CascadeDelete = true
		lines.Fields.Add(budget, singleRelation("account", account.Id, true),
			&core.NumberField{Name: "line_order", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(maxSafeNumber)})
		for month := 1; month <= 12; month++ {
			lines.Fields.Add(centsField(fmt.Sprintf("month_%d_cents", month), true))
		}
		lines.AddIndex("idx_budget_lines_budget_account", true, "budget, account", "")
		return app.Save(lines)
	}, func(app core.App) error {
		for _, name := range []string{"budget_lines", "budgets"} {
			col, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			if err := app.Delete(col); err != nil {
				return err
			}
		}
		return nil
	})
}
