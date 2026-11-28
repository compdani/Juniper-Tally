package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		runs, err := app.FindCollectionByNameOrId("pay_runs")
		if err != nil {
			return err
		}
		accounts, err := app.FindCollectionByNameOrId("accounts")
		if err != nil {
			return err
		}
		status := runs.Fields.GetByName("status").(*core.SelectField)
		status.Values = append(append([]string(nil), payRunStatuses...), "paid")
		runs.Fields.Add(singleRelation("bank_account", accounts.Id, false), singleRelation("net_pay_clearing_account", accounts.Id, false))
		if err := app.Save(runs); err != nil {
			return err
		}
		related := map[string]*core.Collection{"pay_run": runs, "bank_account": accounts}
		for name, collection := range map[string]string{
			"company": "companies", "pay_run_item": "pay_run_items", "contact": "contacts", "journal_entry": "journal_entries",
		} {
			related[name], err = app.FindCollectionByNameOrId(collection)
			if err != nil {
				return err
			}
		}
		col := core.NewBaseCollection("payroll_cheques")
		col.Fields.Add(publicIDField(),
			singleRelation("company", related["company"].Id, true), singleRelation("pay_run", related["pay_run"].Id, true),
			singleRelation("pay_run_item", related["pay_run_item"].Id, true), singleRelation("payee_contact", related["contact"].Id, true),
			singleRelation("bank_account", related["bank_account"].Id, true), singleRelation("journal_entry", related["journal_entry"].Id, false),
			&core.TextField{Name: "cheque_no", Max: 40, Required: true},
			&core.TextField{Name: "cheque_date", Max: 10, Pattern: isoDatePattern, Required: true},
			&core.TextField{Name: "payee_name", Max: 255, Required: true},
			&core.SelectField{Name: "status", Required: true, Values: []string{"posted", "voided"}},
			centsField("amount_cents", false),
			&core.DateField{Name: "posted_at"},
			&core.DateField{Name: "voided_at"},
		)
		col.AddIndex("idx_payroll_cheques_public_id", true, "public_id", "")
		col.AddIndex("idx_payroll_cheques_company_bank_number", true, "company, bank_account, cheque_no", "")
		col.AddIndex("idx_payroll_cheques_run_item", true, "pay_run_item", "")
		col.AddIndex("idx_payroll_cheques_status_run", false, "company, pay_run, status", "")
		return app.Save(col)
	}, func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("payroll_cheques")
		if err != nil {
			return err
		}
		if err := app.Delete(col); err != nil {
			return err
		}
		runs, err := app.FindCollectionByNameOrId("pay_runs")
		if err != nil {
			return err
		}
		if _, err := app.DB().NewQuery("UPDATE pay_runs SET status = 'posted' WHERE status = 'paid'").Execute(); err != nil {
			return err
		}
		runs.Fields.GetByName("status").(*core.SelectField).Values = payRunStatuses
		runs.Fields.RemoveByName("bank_account")
		runs.Fields.RemoveByName("net_pay_clearing_account")
		return app.Save(runs)
	})
}
