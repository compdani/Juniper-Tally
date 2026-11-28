package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		company, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		invoices, err := app.FindCollectionByNameOrId("invoices")
		if err != nil {
			return err
		}
		invoices.Fields.Add(&core.TextField{Name: "customer_message", Max: 4000})
		if err := app.Save(invoices); err != nil {
			return err
		}
		proposals := core.NewBaseCollection("mcp_write_proposals")
		proposals.Fields.Add(
			singleRelation("company", company.Id, true),
			&core.TextField{Name: "actor", Required: true, Max: 64},
			&core.TextField{Name: "credential", Required: true, Max: 64},
			&core.TextField{Name: "token_hash", Required: true, Min: 64, Max: 64, Hidden: true},
			&core.TextField{Name: "payload_hash", Required: true, Min: 64, Max: 64, Hidden: true},
			&core.TextField{Name: "payload", Required: true, Max: 131072, Hidden: true},
			&core.TextField{Name: "preview", Required: true, Max: 65536, Hidden: true},
			&core.DateField{Name: "expires_at", Required: true},
			&core.TextField{Name: "result", Max: 65536, Hidden: true},
			&core.DateField{Name: "confirmed_at"},
			&core.AutodateField{Name: "created", OnCreate: true},
		)
		proposals.AddIndex("idx_mcp_proposals_token", true, "`token_hash`", "")
		proposals.AddIndex("idx_mcp_proposals_expiry", false, "`expires_at`", "")
		return app.Save(proposals)
	}, func(app core.App) error {
		proposals, err := app.FindCollectionByNameOrId("mcp_write_proposals")
		if err != nil {
			return err
		}
		if err := app.Delete(proposals); err != nil {
			return err
		}
		invoices, err := app.FindCollectionByNameOrId("invoices")
		if err != nil {
			return err
		}
		invoices.Fields.RemoveByName("customer_message")
		return app.Save(invoices)
	})
}
