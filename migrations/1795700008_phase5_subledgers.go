package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

var (
	itemTypes = []string{
		"inventory",
		"non_inventory",
		"service",
		"bundle",
	}

	invoiceStatuses = []string{
		"draft",
		"posted",
		"partial",
		"paid",
		"voided",
	}

	creditMemoStatuses = []string{
		"draft",
		"posted",
		"voided",
	}

	receiptStatuses = []string{
		"draft",
		"posted",
		"voided",
	}

	billTypes = []string{
		"vendor",
		"employee_reimbursement",
	}

	billStatuses = []string{
		"draft",
		"posted",
		"partial",
		"paid",
		"voided",
	}

	billPaymentStatuses = []string{
		"draft",
		"posted",
		"voided",
	}

	depositStatuses = []string{
		"draft",
		"posted",
		"voided",
	}

	chequeStatuses = []string{
		"draft",
		"posted",
		"voided",
	}

	stockAdjustmentReasons = []string{
		"opening_balance",
		"count_correction",
		"damage",
		"shrinkage",
		"other",
	}

	assetStatuses = []string{
		"active",
		"fully_depreciated",
		"disposed",
	}

	decimalQuantityPattern = `^-?(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$`
)

func init() {
	m.Register(func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return fmt.Errorf("find companies collection: %w", err)
		}
		users, err := txApp.FindCollectionByNameOrId("users")
		if err != nil {
			return fmt.Errorf("find users collection: %w", err)
		}
		accounts, err := txApp.FindCollectionByNameOrId("accounts")
		if err != nil {
			return fmt.Errorf("find accounts collection: %w", err)
		}
		journals, err := txApp.FindCollectionByNameOrId("journal_entries")
		if err != nil {
			return fmt.Errorf("find journal_entries collection: %w", err)
		}
		journalLines, err := txApp.FindCollectionByNameOrId("journal_lines")
		if err != nil {
			return fmt.Errorf("find journal_lines collection: %w", err)
		}

		contacts, err := createContactsCollection(txApp, companies)
		if err != nil {
			return err
		}

		journalLines.Fields.Add(singleRelation("contact", contacts.Id, false))
		if err := txApp.Save(journalLines); err != nil {
			return fmt.Errorf("add journal_lines.contact relation: %w", err)
		}

		itemCategories, err := createItemCategoriesCollection(txApp, companies)
		if err != nil {
			return err
		}
		items, err := createItemsCollection(txApp, companies, itemCategories, accounts)
		if err != nil {
			return err
		}

		invoices, err := createInvoicesCollection(txApp, companies, contacts, journals, users)
		if err != nil {
			return err
		}
		if err := createInvoiceLinesCollection(txApp, companies, invoices, accounts); err != nil {
			return err
		}

		creditMemos, err := createCreditMemosCollection(txApp, companies, contacts, journals, users)
		if err != nil {
			return err
		}
		if err := createCreditMemoLinesCollection(txApp, companies, creditMemos, accounts); err != nil {
			return err
		}

		receipts, err := createCustomerReceiptsCollection(txApp, companies, contacts, accounts, journals, users)
		if err != nil {
			return err
		}
		if err := createReceiptApplicationsCollection(txApp, companies, receipts, invoices); err != nil {
			return err
		}

		bills, err := createBillsCollection(txApp, companies, contacts, journals, users)
		if err != nil {
			return err
		}
		if err := createBillLinesCollection(txApp, companies, bills, accounts); err != nil {
			return err
		}

		billPayments, err := createBillPaymentsCollection(txApp, companies, contacts, accounts, journals, users)
		if err != nil {
			return err
		}
		if err := createBillPaymentApplicationsCollection(txApp, companies, billPayments, bills); err != nil {
			return err
		}

		deposits, err := createDepositsCollection(txApp, companies, accounts, journals, users)
		if err != nil {
			return err
		}
		if err := createDepositLinesCollection(txApp, companies, deposits, accounts, contacts); err != nil {
			return err
		}

		cheques, err := createChequesCollection(txApp, companies, contacts, accounts, journals, users)
		if err != nil {
			return err
		}
		if err := createChequeLinesCollection(txApp, companies, cheques, accounts, contacts); err != nil {
			return err
		}

		stockAdjustments, err := createStockAdjustmentsCollection(txApp, companies, journals, users)
		if err != nil {
			return err
		}
		if err := createStockAdjustmentLinesCollection(txApp, companies, stockAdjustments, items); err != nil {
			return err
		}

		assetCategories, err := createAssetCategoriesCollection(txApp, companies, accounts)
		if err != nil {
			return err
		}
		if err := createAssetsCollection(txApp, companies, assetCategories, accounts, journals); err != nil {
			return err
		}

		return nil
	}, func(txApp core.App) error {
		if journalLines, err := txApp.FindCollectionByNameOrId("journal_lines"); err == nil && journalLines != nil {
			journalLines.Fields.RemoveByName("contact")
			if err := txApp.Save(journalLines); err != nil {
				return fmt.Errorf("drop journal_lines.contact: %w", err)
			}
		}

		for _, name := range []string{
			"assets",
			"asset_categories",
			"stock_adjustment_lines",
			"stock_adjustments",
			"cheque_lines",
			"cheques",
			"deposit_lines",
			"deposits",
			"bill_payment_applications",
			"bill_payments",
			"bill_lines",
			"bills",
			"receipt_applications",
			"customer_receipts",
			"credit_memo_lines",
			"credit_memos",
			"invoice_lines",
			"invoices",
			"items",
			"item_categories",
			"contacts",
		} {
			if col, err := txApp.FindCollectionByNameOrId(name); err == nil && col != nil {
				if err := txApp.Delete(col); err != nil {
					return fmt.Errorf("delete %s collection: %w", name, err)
				}
			}
		}
		return nil
	})
}

func createContactsCollection(txApp core.App, companies *core.Collection) (*core.Collection, error) {
	col := core.NewBaseCollection("contacts")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		&core.TextField{Name: "display_name", Required: true, Max: 255},
		&core.TextField{Name: "company_name", Max: 255},
		&core.TextField{Name: "first_name", Max: 120},
		&core.TextField{Name: "last_name", Max: 120},
		&core.TextField{Name: "email", Max: 255},
		&core.TextField{Name: "phone", Max: 64},
		&core.TextField{Name: "tax_number", Max: 64},
		&core.BoolField{Name: "is_customer"},
		&core.BoolField{Name: "is_vendor"},
		&core.BoolField{Name: "is_employee"},
		&core.TextField{Name: "billing_line1", Max: 255},
		&core.TextField{Name: "billing_line2", Max: 255},
		&core.TextField{Name: "billing_city", Max: 120},
		&core.TextField{Name: "billing_region", Max: 120},
		&core.TextField{Name: "billing_postal_code", Max: 40},
		&core.TextField{Name: "billing_country", Max: 8},
		&core.TextField{Name: "shipping_line1", Max: 255},
		&core.TextField{Name: "shipping_line2", Max: 255},
		&core.TextField{Name: "shipping_city", Max: 120},
		&core.TextField{Name: "shipping_region", Max: 120},
		&core.TextField{Name: "shipping_postal_code", Max: 40},
		&core.TextField{Name: "shipping_country", Max: 8},
		&core.TextField{Name: "notes", Max: longTextMax},
		&core.BoolField{Name: "is_active"},
		&core.DateField{Name: "deleted_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_contacts_public_id", true, "`public_id`", "")
	col.AddIndex("idx_contacts_company_display_name", false, "`company`, `display_name`", "")
	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("create contacts collection: %w", err)
	}
	return col, nil
}

func createItemCategoriesCollection(txApp core.App, companies *core.Collection) (*core.Collection, error) {
	col := core.NewBaseCollection("item_categories")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		&core.TextField{Name: "name", Required: true, Max: 255},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_item_categories_public_id", true, "`public_id`", "")
	col.AddIndex("idx_item_categories_company_name", false, "`company`, `name`", "")
	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("create item_categories collection: %w", err)
	}
	return col, nil
}

func createItemsCollection(txApp core.App, companies, categories, accounts *core.Collection) (*core.Collection, error) {
	col := core.NewBaseCollection("items")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("item_category", categories.Id, false),
		&core.TextField{Name: "sku", Max: 100},
		&core.TextField{Name: "name", Required: true, Max: 255},
		&core.TextField{Name: "description", Max: longTextMax},
		&core.SelectField{Name: "type", Values: itemTypes, Required: true, MaxSelect: 1},
		&core.BoolField{Name: "track_inventory"},
		singleRelation("income_account", accounts.Id, false),
		singleRelation("expense_account", accounts.Id, false),
		singleRelation("inventory_asset_account", accounts.Id, false),
		singleRelation("cogs_account", accounts.Id, false),
		centsField("default_price_cents", false),
		&core.TextField{Name: "reorder_point", Max: 32, Pattern: decimalQuantityPattern},
		&core.TextField{Name: "qty_on_hand", Max: 32, Pattern: decimalQuantityPattern},
		centsField("avg_cost_cents", false),
		&core.BoolField{Name: "is_active"},
		&core.DateField{Name: "deleted_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_items_public_id", true, "`public_id`", "")
	col.AddIndex("idx_items_company_sku", false, "`company`, `sku`", "`sku` != ''")
	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("create items collection: %w", err)
	}
	return col, nil
}

func createInvoicesCollection(txApp core.App, companies, contacts, journals, users *core.Collection) (*core.Collection, error) {
	col := core.NewBaseCollection("invoices")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("contact", contacts.Id, true),
		&core.TextField{Name: "invoice_no", Required: true, Max: 120},
		&core.TextField{Name: "invoice_date", Required: true, Max: 10, Pattern: isoDatePattern},
		&core.TextField{Name: "due_date", Required: true, Max: 10, Pattern: isoDatePattern},
		&core.SelectField{Name: "status", Values: invoiceStatuses, Required: true, MaxSelect: 1},
		centsField("subtotal_cents", true),
		centsField("tax_cents", true),
		centsField("total_cents", true),
		centsField("amount_paid_cents", false),
		&core.TextField{Name: "memo", Max: longTextMax},
		&core.BoolField{Name: "is_opening_balance"},
		singleRelation("journal_entry", journals.Id, false),
		&core.DateField{Name: "posted_at"},
		singleRelation("posted_by_user", users.Id, false),
		&core.DateField{Name: "deleted_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_invoices_public_id", true, "`public_id`", "")
	col.AddIndex("idx_invoices_company_no", true, "`company`, `invoice_no`", "")
	col.AddIndex("idx_invoices_company_journal", false, "`company`, `journal_entry`", "")
	col.AddIndex("idx_invoices_company_contact_date", false, "`company`, `contact`, `invoice_date`", "")
	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("create invoices collection: %w", err)
	}
	return col, nil
}

func createInvoiceLinesCollection(txApp core.App, companies, invoices, accounts *core.Collection) error {
	col := core.NewBaseCollection("invoice_lines")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("invoice", invoices.Id, true),
		singleRelation("account", accounts.Id, true),
		&core.TextField{Name: "description", Max: longTextMax},
		&core.TextField{Name: "quantity", Required: true, Max: 32, Pattern: decimalQuantityPattern},
		centsField("unit_price_cents", true),
		centsField("line_subtotal_cents", true),
		centsField("line_tax_cents", true),
		centsField("line_total_cents", true),
		&core.NumberField{Name: "line_order", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(65535)},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_invoice_lines_public_id", true, "`public_id`", "")
	col.AddIndex("idx_invoice_lines_invoice_order", false, "`invoice`, `line_order`", "")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create invoice_lines collection: %w", err)
	}
	return nil
}

func createCreditMemosCollection(txApp core.App, companies, contacts, journals, users *core.Collection) (*core.Collection, error) {
	col := core.NewBaseCollection("credit_memos")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("contact", contacts.Id, true),
		&core.TextField{Name: "credit_memo_no", Required: true, Max: 120},
		&core.TextField{Name: "credit_memo_date", Required: true, Max: 10, Pattern: isoDatePattern},
		&core.SelectField{Name: "status", Values: creditMemoStatuses, Required: true, MaxSelect: 1},
		centsField("subtotal_cents", true),
		centsField("tax_cents", true),
		centsField("total_cents", true),
		&core.TextField{Name: "memo", Max: longTextMax},
		singleRelation("journal_entry", journals.Id, false),
		&core.DateField{Name: "posted_at"},
		singleRelation("posted_by_user", users.Id, false),
		&core.DateField{Name: "deleted_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_credit_memos_public_id", true, "`public_id`", "")
	col.AddIndex("idx_credit_memos_company_no", true, "`company`, `credit_memo_no`", "")
	col.AddIndex("idx_credit_memos_company_journal", false, "`company`, `journal_entry`", "")
	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("create credit_memos collection: %w", err)
	}
	return col, nil
}

func createCreditMemoLinesCollection(txApp core.App, companies, creditMemos, accounts *core.Collection) error {
	col := core.NewBaseCollection("credit_memo_lines")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("credit_memo", creditMemos.Id, true),
		singleRelation("account", accounts.Id, true),
		&core.TextField{Name: "description", Max: longTextMax},
		&core.TextField{Name: "quantity", Required: true, Max: 32, Pattern: decimalQuantityPattern},
		centsField("unit_price_cents", true),
		centsField("line_subtotal_cents", true),
		centsField("line_tax_cents", true),
		centsField("line_total_cents", true),
		&core.NumberField{Name: "line_order", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(65535)},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_credit_memo_lines_public_id", true, "`public_id`", "")
	col.AddIndex("idx_credit_memo_lines_cm_order", false, "`credit_memo`, `line_order`", "")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create credit_memo_lines collection: %w", err)
	}
	return nil
}

func createCustomerReceiptsCollection(txApp core.App, companies, contacts, accounts, journals, users *core.Collection) (*core.Collection, error) {
	col := core.NewBaseCollection("customer_receipts")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("contact", contacts.Id, true),
		&core.TextField{Name: "receipt_no", Required: true, Max: 120},
		&core.TextField{Name: "receipt_date", Required: true, Max: 10, Pattern: isoDatePattern},
		singleRelation("deposit_to_account", accounts.Id, true),
		&core.TextField{Name: "reference", Max: 120},
		centsField("amount_cents", false),
		&core.TextField{Name: "memo", Max: longTextMax},
		&core.SelectField{Name: "status", Values: receiptStatuses, Required: true, MaxSelect: 1},
		singleRelation("journal_entry", journals.Id, false),
		&core.DateField{Name: "posted_at"},
		singleRelation("posted_by_user", users.Id, false),
		&core.DateField{Name: "deleted_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_customer_receipts_public_id", true, "`public_id`", "")
	col.AddIndex("idx_customer_receipts_company_no", true, "`company`, `receipt_no`", "")
	col.AddIndex("idx_customer_receipts_company_journal", false, "`company`, `journal_entry`", "")
	col.AddIndex("idx_customer_receipts_company_contact_date", false, "`company`, `contact`, `receipt_date`", "")
	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("create customer_receipts collection: %w", err)
	}
	return col, nil
}

func createReceiptApplicationsCollection(txApp core.App, companies, receipts, invoices *core.Collection) error {
	col := core.NewBaseCollection("receipt_applications")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("customer_receipt", receipts.Id, true),
		singleRelation("invoice", invoices.Id, true),
		centsField("amount_cents", false),
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_receipt_applications_public_id", true, "`public_id`", "")
	col.AddIndex("idx_receipt_applications_receipt", false, "`customer_receipt`", "")
	col.AddIndex("idx_receipt_applications_invoice", false, "`invoice`", "")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create receipt_applications collection: %w", err)
	}
	return nil
}

func createBillsCollection(txApp core.App, companies, contacts, journals, users *core.Collection) (*core.Collection, error) {
	col := core.NewBaseCollection("bills")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("contact", contacts.Id, true),
		&core.SelectField{Name: "bill_type", Values: billTypes, Required: true, MaxSelect: 1},
		&core.TextField{Name: "bill_no", Required: true, Max: 120},
		&core.TextField{Name: "vendor_reference", Max: 120},
		&core.TextField{Name: "bill_date", Required: true, Max: 10, Pattern: isoDatePattern},
		&core.TextField{Name: "due_date", Required: true, Max: 10, Pattern: isoDatePattern},
		&core.SelectField{Name: "status", Values: billStatuses, Required: true, MaxSelect: 1},
		centsField("subtotal_cents", true),
		centsField("tax_cents", true),
		centsField("total_cents", true),
		centsField("amount_paid_cents", false),
		&core.TextField{Name: "memo", Max: longTextMax},
		&core.BoolField{Name: "is_opening_balance"},
		singleRelation("journal_entry", journals.Id, false),
		&core.DateField{Name: "posted_at"},
		singleRelation("posted_by_user", users.Id, false),
		&core.DateField{Name: "deleted_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_bills_public_id", true, "`public_id`", "")
	col.AddIndex("idx_bills_company_no", true, "`company`, `bill_no`", "")
	col.AddIndex("idx_bills_company_journal", false, "`company`, `journal_entry`", "")
	col.AddIndex("idx_bills_company_contact_date", false, "`company`, `contact`, `bill_date`", "")
	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("create bills collection: %w", err)
	}
	return col, nil
}

func createBillLinesCollection(txApp core.App, companies, bills, accounts *core.Collection) error {
	col := core.NewBaseCollection("bill_lines")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("bill", bills.Id, true),
		singleRelation("account", accounts.Id, true),
		&core.TextField{Name: "description", Max: longTextMax},
		&core.TextField{Name: "quantity", Required: true, Max: 32, Pattern: decimalQuantityPattern},
		centsField("unit_price_cents", true),
		centsField("line_subtotal_cents", true),
		centsField("line_tax_cents", true),
		centsField("line_total_cents", true),
		&core.NumberField{Name: "line_order", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(65535)},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_bill_lines_public_id", true, "`public_id`", "")
	col.AddIndex("idx_bill_lines_bill_order", false, "`bill`, `line_order`", "")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create bill_lines collection: %w", err)
	}
	return nil
}

func createBillPaymentsCollection(txApp core.App, companies, contacts, accounts, journals, users *core.Collection) (*core.Collection, error) {
	col := core.NewBaseCollection("bill_payments")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("contact", contacts.Id, true),
		&core.SelectField{Name: "payment_type", Values: billTypes, Required: true, MaxSelect: 1},
		&core.TextField{Name: "payment_no", Required: true, Max: 120},
		&core.TextField{Name: "payment_date", Required: true, Max: 10, Pattern: isoDatePattern},
		singleRelation("paid_from_account", accounts.Id, true),
		&core.TextField{Name: "reference", Max: 120},
		centsField("amount_cents", false),
		&core.TextField{Name: "memo", Max: longTextMax},
		&core.SelectField{Name: "status", Values: billPaymentStatuses, Required: true, MaxSelect: 1},
		singleRelation("journal_entry", journals.Id, false),
		&core.DateField{Name: "posted_at"},
		singleRelation("posted_by_user", users.Id, false),
		&core.DateField{Name: "deleted_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_bill_payments_public_id", true, "`public_id`", "")
	col.AddIndex("idx_bill_payments_company_no", true, "`company`, `payment_no`", "")
	col.AddIndex("idx_bill_payments_company_journal", false, "`company`, `journal_entry`", "")
	col.AddIndex("idx_bill_payments_company_contact_date", false, "`company`, `contact`, `payment_date`", "")
	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("create bill_payments collection: %w", err)
	}
	return col, nil
}

func createBillPaymentApplicationsCollection(txApp core.App, companies, payments, bills *core.Collection) error {
	col := core.NewBaseCollection("bill_payment_applications")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("bill_payment", payments.Id, true),
		singleRelation("bill", bills.Id, true),
		centsField("amount_cents", false),
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_bill_payment_apps_public_id", true, "`public_id`", "")
	col.AddIndex("idx_bill_payment_apps_payment", false, "`bill_payment`", "")
	col.AddIndex("idx_bill_payment_apps_bill", false, "`bill`", "")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create bill_payment_applications collection: %w", err)
	}
	return nil
}

func createDepositsCollection(txApp core.App, companies, accounts, journals, users *core.Collection) (*core.Collection, error) {
	col := core.NewBaseCollection("deposits")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("bank_account", accounts.Id, true),
		&core.TextField{Name: "deposit_no", Required: true, Max: 120},
		&core.TextField{Name: "deposit_date", Required: true, Max: 10, Pattern: isoDatePattern},
		centsField("amount_cents", false),
		&core.TextField{Name: "memo", Max: longTextMax},
		&core.SelectField{Name: "status", Values: depositStatuses, Required: true, MaxSelect: 1},
		singleRelation("journal_entry", journals.Id, false),
		&core.DateField{Name: "posted_at"},
		singleRelation("posted_by_user", users.Id, false),
		&core.DateField{Name: "deleted_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_deposits_public_id", true, "`public_id`", "")
	col.AddIndex("idx_deposits_company_no", true, "`company`, `deposit_no`", "")
	col.AddIndex("idx_deposits_company_journal", false, "`company`, `journal_entry`", "")
	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("create deposits collection: %w", err)
	}
	return col, nil
}

func createDepositLinesCollection(txApp core.App, companies, deposits, accounts, contacts *core.Collection) error {
	col := core.NewBaseCollection("deposit_lines")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("deposit", deposits.Id, true),
		singleRelation("account", accounts.Id, true),
		singleRelation("contact", contacts.Id, false),
		&core.TextField{Name: "description", Max: longTextMax},
		centsField("amount_cents", true),
		&core.NumberField{Name: "line_order", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(65535)},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_deposit_lines_public_id", true, "`public_id`", "")
	col.AddIndex("idx_deposit_lines_deposit_order", false, "`deposit`, `line_order`", "")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create deposit_lines collection: %w", err)
	}
	return nil
}

func createChequesCollection(txApp core.App, companies, contacts, accounts, journals, users *core.Collection) (*core.Collection, error) {
	col := core.NewBaseCollection("cheques")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("bank_account", accounts.Id, true),
		&core.TextField{Name: "cheque_no", Required: true, Max: 120},
		&core.TextField{Name: "cheque_date", Required: true, Max: 10, Pattern: isoDatePattern},
		singleRelation("payee_contact", contacts.Id, false),
		&core.TextField{Name: "payee_name", Max: 255},
		centsField("amount_cents", false),
		&core.TextField{Name: "memo", Max: longTextMax},
		&core.SelectField{Name: "status", Values: chequeStatuses, Required: true, MaxSelect: 1},
		singleRelation("journal_entry", journals.Id, false),
		&core.DateField{Name: "posted_at"},
		singleRelation("posted_by_user", users.Id, false),
		&core.DateField{Name: "deleted_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_cheques_public_id", true, "`public_id`", "")
	col.AddIndex("idx_cheques_company_no", false, "`company`, `cheque_no`", "")
	col.AddIndex("idx_cheques_company_journal", false, "`company`, `journal_entry`", "")
	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("create cheques collection: %w", err)
	}
	return col, nil
}

func createChequeLinesCollection(txApp core.App, companies, cheques, accounts, contacts *core.Collection) error {
	col := core.NewBaseCollection("cheque_lines")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("cheque", cheques.Id, true),
		singleRelation("account", accounts.Id, true),
		singleRelation("contact", contacts.Id, false),
		&core.TextField{Name: "description", Max: longTextMax},
		centsField("amount_cents", true),
		centsField("tax_cents", true),
		&core.NumberField{Name: "line_order", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(65535)},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_cheque_lines_public_id", true, "`public_id`", "")
	col.AddIndex("idx_cheque_lines_cheque_order", false, "`cheque`, `line_order`", "")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create cheque_lines collection: %w", err)
	}
	return nil
}

func createStockAdjustmentsCollection(txApp core.App, companies, journals, users *core.Collection) (*core.Collection, error) {
	col := core.NewBaseCollection("stock_adjustments")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		&core.TextField{Name: "adjustment_no", Required: true, Max: 80},
		&core.TextField{Name: "adjustment_date", Required: true, Max: 10, Pattern: isoDatePattern},
		&core.SelectField{Name: "reason", Values: stockAdjustmentReasons, Required: true, MaxSelect: 1},
		&core.TextField{Name: "notes", Max: longTextMax},
		singleRelation("journal_entry", journals.Id, false),
		&core.DateField{Name: "posted_at"},
		singleRelation("posted_by_user", users.Id, false),
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_stock_adjustments_public_id", true, "`public_id`", "")
	col.AddIndex("idx_stock_adjustments_company_no", true, "`company`, `adjustment_no`", "")
	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("create stock_adjustments collection: %w", err)
	}
	return col, nil
}

func createStockAdjustmentLinesCollection(txApp core.App, companies, adjustments, items *core.Collection) error {
	col := core.NewBaseCollection("stock_adjustment_lines")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("stock_adjustment", adjustments.Id, true),
		singleRelation("item", items.Id, true),
		&core.TextField{Name: "qty_change", Required: true, Max: 32, Pattern: decimalQuantityPattern},
		centsField("unit_cost_cents", false),
		centsField("value_cents", true),
		&core.NumberField{Name: "line_order", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(65535)},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_stock_adjustment_lines_public_id", true, "`public_id`", "")
	col.AddIndex("idx_stock_adjustment_lines_adj_order", false, "`stock_adjustment`, `line_order`", "")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create stock_adjustment_lines collection: %w", err)
	}
	return nil
}

func createAssetCategoriesCollection(txApp core.App, companies, accounts *core.Collection) (*core.Collection, error) {
	col := core.NewBaseCollection("asset_categories")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		&core.TextField{Name: "name", Required: true, Max: 255},
		singleRelation("asset_account", accounts.Id, false),
		singleRelation("accum_depreciation_account", accounts.Id, false),
		singleRelation("depreciation_expense_account", accounts.Id, false),
		&core.NumberField{Name: "default_useful_life_months", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(1200)},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_asset_categories_public_id", true, "`public_id`", "")
	col.AddIndex("idx_asset_categories_company_name", false, "`company`, `name`", "")
	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("create asset_categories collection: %w", err)
	}
	return col, nil
}

func createAssetsCollection(txApp core.App, companies, categories, accounts, journals *core.Collection) error {
	col := core.NewBaseCollection("assets")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		singleRelation("asset_category", categories.Id, false),
		&core.TextField{Name: "asset_no", Required: true, Max: 80},
		&core.TextField{Name: "name", Required: true, Max: 255},
		&core.TextField{Name: "description", Max: longTextMax},
		&core.TextField{Name: "serial_number", Max: 120},
		&core.TextField{Name: "location", Max: 255},
		singleRelation("asset_account", accounts.Id, true),
		singleRelation("accum_depreciation_account", accounts.Id, false),
		singleRelation("depreciation_expense_account", accounts.Id, false),
		&core.TextField{Name: "acquired_date", Required: true, Max: 10, Pattern: isoDatePattern},
		&core.TextField{Name: "in_service_date", Max: 10, Pattern: isoDatePattern},
		centsField("cost_cents", false),
		centsField("salvage_value_cents", false),
		&core.NumberField{Name: "useful_life_months", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(1200)},
		centsField("accumulated_depreciation_cents", false),
		&core.SelectField{Name: "status", Values: assetStatuses, Required: true, MaxSelect: 1},
		singleRelation("opening_journal_entry", journals.Id, false),
		&core.DateField{Name: "deleted_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_assets_public_id", true, "`public_id`", "")
	col.AddIndex("idx_assets_company_no", true, "`company`, `asset_no`", "")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create assets collection: %w", err)
	}
	return nil
}
