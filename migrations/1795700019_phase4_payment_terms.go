package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return fmt.Errorf("find companies collection: %w", err)
		}

		// Locked collection: every List/View/Create/Update/Delete rule stays nil.
		// The v1 payment-terms adapter is the only writer. A native read
		// projection stays deferred until Lists/Customers/Vendors rules can be
		// expressed; see internal/access.DeferredPhase2Projections.
		//
		// Laravel payment_terms.company_id cascades. PocketBase CascadeDelete on
		// this relation deletes the term when its company is deleted.
		// is_active's Laravel default is true, but BoolField's zero is false, so
		// the v1 create path sets true when the body omits it. days is not
		// Required because PocketBase treats a required number as non-zero and
		// "Due on receipt" stores 0. The API still requires days.
		company := singleRelation("company", companies.Id, true)
		company.CascadeDelete = true
		col := core.NewBaseCollection("payment_terms")
		col.Fields.Add(
			publicIDField(),
			company,
			&core.TextField{Name: "name", Required: true, Max: 255},
			&core.NumberField{Name: "days", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(365)},
			&core.BoolField{Name: "is_active"},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		// public_id is one global sequence, matching the other v1 resources.
		// Names are not unique: the Laravel table and validators allow duplicates.
		// (company, is_active) matches the Laravel index used by active pickers.
		col.AddIndex("idx_payment_terms_public_id", true, "`public_id`", "")
		col.AddIndex("idx_payment_terms_company_active", false, "`company`, `is_active`", "")
		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("create payment_terms collection: %w", err)
		}
		return nil
	}, func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("payment_terms")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := txApp.Delete(col); err != nil {
			return fmt.Errorf("delete payment_terms collection: %w", err)
		}
		return nil
	})
}
