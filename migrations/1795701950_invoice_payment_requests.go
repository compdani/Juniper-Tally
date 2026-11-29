package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// 1795701950 creates Laravel's invoice_payment_requests milestones
// (database/migrations/2026_06_27_000004_create_invoice_payment_requests.php):
// deposit and progress requests tracked over the invoice's single AR balance.
// The status stored here is requested/cancelled; "paid" is derived from the
// invoice's cumulative payments and never persisted.
func init() {
	m.Register(func(app core.App) error {
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		invoices, err := app.FindCollectionByNameOrId("invoices")
		if err != nil {
			return err
		}
		col := core.NewBaseCollection("invoice_payment_requests")
		col.Fields.Add(
			&core.NumberField{Name: "public_id", OnlyInt: true, Min: numberLimit(1), Max: numberLimit(maxSafeNumber)},
			singleRelation("company", companies.Id, true),
			singleRelation("invoice", invoices.Id, true),
			&core.TextField{Name: "label", Max: 255},
			&core.SelectField{Name: "request_type", Required: true, Values: []string{"percent", "fixed"}, MaxSelect: 1},
			&core.TextField{Name: "percent", Max: 20, Pattern: `^(?:0|[0-9]{1,3})(?:\.[0-9]{1,4})?$`},
			centsField("amount_cents", false),
			&core.TextField{Name: "due_date", Max: 10, Pattern: isoDatePattern},
			&core.SelectField{Name: "status", Required: true, Values: []string{"requested", "cancelled"}, MaxSelect: 1},
			&core.NumberField{Name: "sort_order", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(65535)},
			&core.DateField{Name: "deleted_at"},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		col.AddIndex("idx_invoice_payment_requests_public_id", true, "`public_id`", "")
		col.AddIndex("idx_invoice_payment_requests_company_invoice", false, "`company`, `invoice`, `sort_order`", "")
		return app.Save(col)
	}, func(app core.App) error {
		return deleteCollectionIfPresent(app, "invoice_payment_requests")
	})
}
