package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// 1795701958 adds the staff attribution Laravel keeps on payroll cheques and
// tax-return payments: posted_by_user_id and voided_by_user_id.
func init() {
	m.Register(func(app core.App) error {
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		for _, name := range []string{"payroll_cheques", "tax_return_payments"} {
			col, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			if col.Fields.GetByName("posted_by_user") == nil {
				col.Fields.Add(singleRelation("posted_by_user", users.Id, false))
			}
			if col.Fields.GetByName("voided_by_user") == nil {
				col.Fields.Add(singleRelation("voided_by_user", users.Id, false))
			}
			if err := app.Save(col); err != nil {
				return err
			}
		}
		return nil
	}, func(app core.App) error {
		for _, name := range []string{"payroll_cheques", "tax_return_payments"} {
			col, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			col.Fields.RemoveByName("posted_by_user")
			col.Fields.RemoveByName("voided_by_user")
			if err := app.Save(col); err != nil {
				return err
			}
		}
		return nil
	})
}
