package migrations

import (
	"database/sql"
	"errors"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// companyWarnDuplicateBillNo maps Laravel's
// companies.warn_duplicate_bill_no preference (default true), which the bill
// form uses to warn when a supplier already has a live bill with the same
// vendor reference.
func init() {
	m.Register(func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		if col.Fields.GetByName("warn_duplicate_bill_no") == nil {
			col.Fields.Add(&core.BoolField{Name: "warn_duplicate_bill_no"})
			if err := txApp.Save(col); err != nil {
				return err
			}
		}
		// Laravel's column defaults to true for every existing company.
		_, err = txApp.DB().NewQuery("UPDATE companies SET warn_duplicate_bill_no = 1").Execute()
		return err
	}, func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		col.Fields.RemoveByName("warn_duplicate_bill_no")
		return txApp.Save(col)
	})
}
