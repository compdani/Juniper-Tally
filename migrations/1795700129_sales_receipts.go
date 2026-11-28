package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(createSalesReceipts, dropSalesReceipts)
}

func createSalesReceipts(app core.App) error {
	ids := make(map[string]string)
	for _, name := range []string{"companies", "contacts", "accounts", "payment_methods", "journal_entries", "users", "items", "tax_codes"} {
		col, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			return err
		}
		ids[name] = col.Id
	}
	receipts := core.NewBaseCollection("sales_receipts")
	receipts.Fields.Add(
		publicIDField(),
		singleRelation("company", ids["companies"], true),
		singleRelation("contact", ids["contacts"], false),
		singleRelation("deposit_to_account", ids["accounts"], true),
		singleRelation("payment_method", ids["payment_methods"], false),
		singleRelation("journal_entry", ids["journal_entries"], false),
		singleRelation("posted_by_user", ids["users"], false),
		singleRelation("voided_by_user", ids["users"], false),
		&core.TextField{Name: "sales_receipt_no", Required: true, Max: 40},
		&core.TextField{Name: "receipt_date", Required: true, Pattern: isoDatePattern, Max: 10},
		&core.SelectField{Name: "status", Values: []string{"draft", "posted", "voided"}, MaxSelect: 1, Required: true},
		&core.TextField{Name: "reference", Max: 100},
		&core.TextField{Name: "memo", Max: longTextMax},
		&core.TextField{Name: "currency_code", Max: 3},
		&core.TextField{Name: "fx_rate", Max: 32},
		centsField("subtotal_cents", true),
		centsField("tax_cents", true),
		centsField("total_cents", true),
		centsField("home_total_cents", false),
		&core.DateField{Name: "posted_at"},
		&core.DateField{Name: "voided_at"},
		&core.DateField{Name: "deleted_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	receipts.AddIndex("idx_sales_receipts_public_id", true, "public_id", "")
	receipts.AddIndex("idx_sales_receipts_company_number", true, "company, sales_receipt_no", "")
	receipts.AddIndex("idx_sales_receipts_company_date", false, "company, receipt_date", "")
	if err := app.Save(receipts); err != nil {
		return err
	}
	lines := core.NewBaseCollection("sales_receipt_lines")
	lines.Fields.Add(
		publicIDField(),
		singleRelation("company", ids["companies"], true),
		singleRelation("sales_receipt", receipts.Id, true),
		singleRelation("account", ids["accounts"], true),
		singleRelation("item", ids["items"], false),
		singleRelation("tax_code", ids["tax_codes"], false),
		singleRelation("secondary_tax_code", ids["tax_codes"], false),
		&core.TextField{Name: "description", Max: longTextMax},
		&core.TextField{Name: "service_date", Pattern: isoDatePattern, Max: 10},
		&core.TextField{Name: "quantity", Required: true, Max: 32, Pattern: decimalQuantityPattern},
		&core.TextField{Name: "line_discount_pct", Max: 24},
		centsField("unit_price_cents", true),
		centsField("line_discount_cents", false),
		centsField("line_subtotal_cents", true),
		centsField("line_tax_cents", true),
		centsField("secondary_tax_cents", true),
		centsField("line_total_cents", true),
		&core.NumberField{Name: "line_order", OnlyInt: true, Min: numberLimit(0)},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	lines.AddIndex("idx_sales_receipt_lines_public_id", true, "public_id", "")
	lines.AddIndex("idx_sales_receipt_lines_receipt_order", false, "sales_receipt, line_order", "")
	if err := app.Save(lines); err != nil {
		return err
	}
	deposits, err := app.FindCollectionByNameOrId("deposit_lines")
	if err != nil {
		return err
	}
	deposits.Fields.Add(singleRelation("sales_receipt", receipts.Id, false))
	deposits.AddIndex("idx_deposit_lines_company_sales_receipt", false, "company, sales_receipt", "")
	if err := app.Save(deposits); err != nil {
		return err
	}
	current, err := editLockResourceValues(app)
	if err != nil {
		return err
	}
	at := slices.Index(current, "tax_returns")
	return setEditLockResources(app, slices.Insert(slices.Clone(current), at+1, "sales_receipts"))
}

func dropSalesReceipts(app core.App) error {
	if err := deleteEditLocksForResource(app, "sales_receipts"); err != nil {
		return err
	}
	current, err := editLockResourceValues(app)
	if err != nil {
		return err
	}
	if err := setEditLockResources(app, slices.DeleteFunc(slices.Clone(current), func(value string) bool {
		return value == "sales_receipts"
	})); err != nil {
		return err
	}
	deposits, err := app.FindCollectionByNameOrId("deposit_lines")
	if err != nil {
		return err
	}
	deposits.RemoveIndex("idx_deposit_lines_company_sales_receipt")
	deposits.Fields.RemoveByName("sales_receipt")
	if err := app.Save(deposits); err != nil {
		return err
	}
	for _, name := range []string{"sales_receipt_lines", "sales_receipts"} {
		col, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			return err
		}
		if err := app.Delete(col); err != nil {
			return err
		}
	}
	return nil
}
