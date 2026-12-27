package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// credit_memos.sales_receipt names the sales receipt a credit memo refunded,
// so the receipt can't be refunded twice or voided underneath it.
func init() {
	const index = "idx_credit_memos_company_sales_receipt"
	m.Register(func(app core.App) error {
		memos, err := app.FindCollectionByNameOrId("credit_memos")
		if err != nil {
			return err
		}
		receipts, err := app.FindCollectionByNameOrId("sales_receipts")
		if err != nil {
			return err
		}
		memos.Fields.Add(&core.RelationField{Name: "sales_receipt", CollectionId: receipts.Id, MaxSelect: 1})
		memos.AddIndex(index, false, "company, sales_receipt", "sales_receipt != ''")
		return app.Save(memos)
	}, func(app core.App) error {
		memos, err := app.FindCollectionByNameOrId("credit_memos")
		if err != nil {
			return err
		}
		memos.RemoveIndex(index)
		memos.Fields.RemoveByName("sales_receipt")
		return app.Save(memos)
	})
}
