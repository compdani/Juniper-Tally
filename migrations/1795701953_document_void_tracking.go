package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// 1795701953 records who voided a source document and when, for the lifecycle
// rows whose Laravel models carry voided_at / voided_by_user_id. Bills,
// cheques, credit memos, customer receipts, deposits, transfers and stock
// adjustments had no void stamp; tax returns, pay runs and payroll cheques had
// the timestamp but not the actor. The later void commands write both inside
// the same transaction as the reversing entry.
func init() {
	m.Register(func(app core.App) error {
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		for _, name := range []string{"bills", "cheques", "credit_memos", "customer_receipts", "deposits", "transfers", "stock_adjustments", "tax_returns", "pay_runs", "payroll_cheques"} {
			col, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			changed := false
			if col.Fields.GetByName("voided_at") == nil {
				col.Fields.Add(&core.DateField{Name: "voided_at"})
				changed = true
			}
			if col.Fields.GetByName("voided_by_user") == nil {
				col.Fields.Add(singleRelation("voided_by_user", users.Id, false))
				changed = true
			}
			if changed {
				if err := app.Save(col); err != nil {
					return err
				}
			}
		}
		return nil
	}, func(app core.App) error {
		for _, name := range []string{"bills", "cheques", "credit_memos", "customer_receipts", "deposits", "transfers", "stock_adjustments", "tax_returns", "pay_runs", "payroll_cheques"} {
			col, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			col.Fields.RemoveByName("voided_by_user")
			// Only the collections this migration created the timestamp on lose
			// it; stock adjustments, tax returns, pay runs and payroll cheques
			// already had voided_at before this migration.
			switch name {
			case "bills", "cheques", "credit_memos", "customer_receipts", "deposits", "transfers":
				col.Fields.RemoveByName("voided_at")
			}
			if err := app.Save(col); err != nil {
				return err
			}
		}
		return nil
	})
}
