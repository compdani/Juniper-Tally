package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		policies, err := app.FindCollectionByNameOrId("time_off_policies")
		if err != nil {
			return err
		}
		accounts, err := app.FindCollectionByNameOrId("accounts")
		if err != nil {
			return err
		}
		policies.Fields.Add(optionalAccrualAmount("annual_cap_cents"),
			singleRelation("expense_account", accounts.Id, false), singleRelation("liability_account", accounts.Id, false))
		if err := app.Save(policies); err != nil {
			return err
		}
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		items, err := app.FindCollectionByNameOrId("pay_run_items")
		if err != nil {
			return err
		}
		item := singleRelation("pay_run_item", items.Id, true)
		item.CascadeDelete = true
		col := core.NewBaseCollection("pay_run_line_accruals")
		col.Fields.Add(singleRelation("company", companies.Id, true), item,
			&core.TextField{Name: "code", Required: true, Max: 40},
			&core.TextField{Name: "name", Required: true, Max: 255},
			centsField("amount_cents", false),
			centsField("hours_hundredths", false),
			singleRelation("expense_account", accounts.Id, false),
			singleRelation("liability_account", accounts.Id, false),
		)
		col.AddIndex("idx_pay_run_accrual_item_code", false, "pay_run_item, code", "")
		return app.Save(col)
	}, func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("pay_run_line_accruals")
		if err != nil {
			return err
		}
		if err := app.Delete(col); err != nil {
			return err
		}
		policies, err := app.FindCollectionByNameOrId("time_off_policies")
		if err != nil {
			return err
		}
		for _, name := range []string{"annual_cap_cents", "expense_account", "liability_account"} {
			policies.Fields.RemoveByName(name)
		}
		return app.Save(policies)
	})
}
