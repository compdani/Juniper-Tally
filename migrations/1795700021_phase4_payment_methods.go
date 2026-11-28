package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// paymentMethodConsumers lists the Laravel collections whose nullable
// payment_method_id foreign key uses nullOnDelete. PocketBase's optional
// RelationField performs the same cleanup natively when the method is deleted:
// no raw SQL and no cascade delete of the payment or receipt.
var paymentMethodConsumers = []string{"bill_payments", "customer_receipts"}

func init() {
	m.Register(func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return fmt.Errorf("find companies collection: %w", err)
		}

		// Locked collection: every List/View/Create/Update/Delete rule stays nil.
		// The v1 payment-methods adapter is the only writer. A native read
		// projection stays deferred until Lists rules can be expressed; see
		// internal/access.DeferredPhase2Projections.
		//
		// Laravel payment_methods.company_id cascades. PocketBase CascadeDelete on
		// this relation deletes the method when its company is deleted.
		// is_active's Laravel default is true, but BoolField's zero is false, so
		// the v1 create path sets true when the body omits it. is_cheque and
		// is_card default to false, which already matches the native zero value.
		company := singleRelation("company", companies.Id, true)
		company.CascadeDelete = true
		col := core.NewBaseCollection("payment_methods")
		col.Fields.Add(
			publicIDField(),
			company,
			&core.TextField{Name: "name", Required: true, Max: 255},
			&core.BoolField{Name: "is_cheque"},
			&core.BoolField{Name: "is_card"},
			&core.BoolField{Name: "is_active"},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		// public_id is one global sequence, matching the other v1 resources.
		// Names are not unique: the Laravel table and validators allow duplicates.
		// (company, is_active) matches the Laravel index used by active pickers.
		col.AddIndex("idx_payment_methods_public_id", true, "`public_id`", "")
		col.AddIndex("idx_payment_methods_company_active", false, "`company`, `is_active`", "")
		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("create payment_methods collection: %w", err)
		}

		// Mirror the Laravel nullable foreign keys on the sub-ledger rows that
		// already exist natively. Optional, non-cascading relations let PocketBase
		// clear the pointer on delete instead of leaving a dangling id.
		for _, name := range paymentMethodConsumers {
			consumer, err := txApp.FindCollectionByNameOrId(name)
			if err != nil {
				return fmt.Errorf("find %s collection: %w", name, err)
			}
			consumer.Fields.Add(singleRelation("payment_method", col.Id, false))
			consumer.AddIndex("idx_"+name+"_company_payment_method", false, "`company`, `payment_method`", "")
			if err := txApp.Save(consumer); err != nil {
				return fmt.Errorf("add %s.payment_method relation: %w", name, err)
			}
		}
		return nil
	}, func(txApp core.App) error {
		for _, name := range paymentMethodConsumers {
			consumer, err := txApp.FindCollectionByNameOrId(name)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			consumer.RemoveIndex("idx_" + name + "_company_payment_method")
			consumer.Fields.RemoveByName("payment_method")
			if err := txApp.Save(consumer); err != nil {
				return fmt.Errorf("remove %s.payment_method relation: %w", name, err)
			}
		}

		col, err := txApp.FindCollectionByNameOrId("payment_methods")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := txApp.Delete(col); err != nil {
			return fmt.Errorf("delete payment_methods collection: %w", err)
		}
		return nil
	})
}
