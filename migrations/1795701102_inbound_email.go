package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

const (
	companyInboundTokenField   = "inbound_email_token"
	companyInboundEnabledField = "inbound_email_enabled"
)

func init() {
	m.Register(createInboundEmail, dropInboundEmail)
}

// createInboundEmail adds the per-company inbound-mail routing token and switch,
// and the replay-protection receipts table. The token is a bearer routing secret:
// anyone who knows it can deliver mail as a company member, so the companies
// table now holds a secret. Receipts hold only HMAC digests and counts.
func createInboundEmail(app core.App) error {
	companies, err := app.FindCollectionByNameOrId("companies")
	if err != nil {
		return err
	}
	if companies.Fields.GetByName(companyInboundTokenField) == nil {
		companies.Fields.Add(
			&core.TextField{Name: companyInboundTokenField, Max: 64, Hidden: true},
			&core.BoolField{Name: companyInboundEnabledField},
		)
		// Empty tokens are the norm on every company that has never enabled
		// inbound email, so uniqueness is partial.
		companies.AddIndex("idx_companies_inbound_email_token", true, "`inbound_email_token`", "`inbound_email_token` != ''")
		if err := app.Save(companies); err != nil {
			return err
		}
	}

	receipts := core.NewBaseCollection("ll_inbound_email_receipts")
	receipts.Fields.Add(
		singleRelation("company", companies.Id, true),
		&core.TextField{Name: "signature_hash", Required: true, Max: 64},
		&core.TextField{Name: "sender_email", Max: 255},
		&core.NumberField{Name: "staged_count", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(maxSafeNumber)},
		&core.DateField{Name: "received_at", Required: true},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	receipts.AddIndex("idx_inbound_email_receipts_key", true, "`company`, `signature_hash`", "")
	receipts.AddIndex("idx_inbound_email_receipts_company", false, "`company`, `received_at`", "")
	if err := app.Save(receipts); err != nil {
		return err
	}
	return nil
}

func dropInboundEmail(app core.App) error {
	if err := deleteCollectionIfPresent(app, "ll_inbound_email_receipts"); err != nil {
		return err
	}
	companies, err := app.FindCollectionByNameOrId("companies")
	if err != nil {
		return nil
	}
	if companies.Fields.GetByName(companyInboundTokenField) != nil {
		companies.Fields.RemoveByName(companyInboundTokenField)
		companies.Fields.RemoveByName(companyInboundEnabledField)
		companies.RemoveIndex("idx_companies_inbound_email_token")
		return app.Save(companies)
	}
	return nil
}
