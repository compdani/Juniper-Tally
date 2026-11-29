package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(stripeConnectUp, stripeConnectDown)
}

func stripeConnectUp(app core.App) error {
	companies, err := app.FindCollectionByNameOrId("companies")
	if err != nil {
		return err
	}
	companies.Fields.Add(
		&core.TextField{Name: "stripe_account_id", Max: 255},
		&core.DateField{Name: "stripe_connected_at"},
		&core.DateField{Name: "stripe_disconnected_at"},
	)
	companies.AddIndex("idx_companies_stripe_account", true, "stripe_account_id", "stripe_account_id != ''")
	if err := app.Save(companies); err != nil {
		return err
	}
	receipts, err := app.FindCollectionByNameOrId("customer_receipts")
	if err != nil {
		return err
	}
	receipts.Fields.Add(
		&core.TextField{Name: "stripe_payment_intent_id", Max: 255},
		&core.NumberField{Name: "stripe_fee_cents", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(maxSafeNumber)},
	)
	receipts.AddIndex("idx_customer_receipts_stripe_intent", true, "stripe_payment_intent_id", "stripe_payment_intent_id != ''")
	if err := app.Save(receipts); err != nil {
		return err
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	contacts, err := app.FindCollectionByNameOrId("contacts")
	if err != nil {
		return err
	}

	states := core.NewBaseCollection("ll_stripe_oauth_states")
	states.Fields.Add(
		singleRelation("company", companies.Id, true),
		singleRelation("user", users.Id, true),
		&core.TextField{Name: "state_hash", Required: true, Max: 64},
		&core.BoolField{Name: "consumed"},
		&core.DateField{Name: "expires_at", Required: true},
	)
	states.AddIndex("idx_stripe_oauth_state", true, "state_hash", "")
	if err := app.Save(states); err != nil {
		return err
	}

	checkouts := core.NewBaseCollection("ll_stripe_checkouts")
	checkouts.Fields.Add(
		singleRelation("company", companies.Id, true),
		singleRelation("contact", contacts.Id, true),
		&core.TextField{Name: "stripe_account_id", Required: true, Max: 255},
		&core.TextField{Name: "stripe_session_id", Max: 255},
		&core.TextField{Name: "snapshot_hash", Required: true, Max: 64},
		&core.TextField{Name: "currency_code", Required: true, Max: 3},
		&core.NumberField{Name: "amount_cents", Required: true, OnlyInt: true, Min: numberLimit(1), Max: numberLimit(maxSafeNumber)},
		&core.JSONField{Name: "invoice_ids", Required: true, MaxSize: 65536},
		&core.DateField{Name: "expires_at", Required: true},
	)
	checkouts.AddIndex("idx_stripe_checkout_snapshot", false, "company, contact, snapshot_hash, expires_at", "")
	checkouts.AddIndex("idx_stripe_checkout_session", true, "stripe_session_id", "stripe_session_id != ''")
	return app.Save(checkouts)
}

func stripeConnectDown(app core.App) error {
	for _, name := range []string{"ll_stripe_checkouts", "ll_stripe_oauth_states"} {
		if err := deleteCollectionIfPresent(app, name); err != nil {
			return err
		}
	}
	for _, change := range []struct {
		collection string
		index      string
		fields     []string
	}{
		{"customer_receipts", "idx_customer_receipts_stripe_intent", []string{"stripe_payment_intent_id", "stripe_fee_cents"}},
		{"companies", "idx_companies_stripe_account", []string{"stripe_account_id", "stripe_connected_at", "stripe_disconnected_at"}},
	} {
		collection, err := app.FindCollectionByNameOrId(change.collection)
		if err != nil {
			return err
		}
		collection.RemoveIndex(change.index)
		for _, field := range change.fields {
			collection.Fields.RemoveByName(field)
		}
		if err := app.Save(collection); err != nil {
			return err
		}
	}
	return nil
}
