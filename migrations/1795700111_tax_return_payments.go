package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

const taxReturnPayments = "tax_return_payments"

func init() {
	m.Register(func(app core.App) error {
		col := core.NewBaseCollection(taxReturnPayments)
		col.Fields.Add(
			publicIDField(),
			&core.TextField{Name: "payment_no", Max: 40, Required: true},
			&core.TextField{Name: "payment_date", Max: 10, Pattern: isoDatePattern, Required: true},
			&core.SelectField{Name: "direction", Values: []string{"incoming", "outgoing"}, Required: true},
			&core.SelectField{Name: "status", Values: []string{"draft", "posted", "voided"}, Required: true},
			&core.TextField{Name: "reference", Max: 120},
			&core.TextField{Name: "notes", Max: 2000},
			&core.DateField{Name: "posted_at"},
			&core.DateField{Name: "voided_at"},
			&core.DateField{Name: "deleted_at"},
		)
		for _, name := range []string{"net_amount_cents", "penalty_cents", "interest_cents", "commission_cents", "total_cents"} {
			col.Fields.Add(centsField(name, false))
		}
		for _, rel := range []struct {
			name, table string
			required    bool
		}{
			{"company", "companies", true}, {"tax_return", "tax_returns", true}, {"bank_account", "accounts", true},
			{"payment_method", "payment_methods", false}, {"penalty_account", "accounts", false},
			{"interest_account", "accounts", false}, {"commission_account", "accounts", false},
			{"journal_entry", "journal_entries", false},
		} {
			parent, err := app.FindCollectionByNameOrId(rel.table)
			if err != nil {
				return err
			}
			col.Fields.Add(singleRelation(rel.name, parent.Id, rel.required))
		}
		col.AddIndex("idx_tax_return_payments_public_id", true, "public_id", "")
		col.AddIndex("idx_tax_return_payments_company_number", true, "company, payment_no", "")
		col.AddIndex("idx_tax_return_payments_company_date", false, "company, payment_date", "")
		return app.Save(col)
	}, func(app core.App) error {
		col, err := app.FindCollectionByNameOrId(taxReturnPayments)
		if err != nil {
			return err
		}
		return app.Delete(col)
	})
}
