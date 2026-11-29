package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		c := core.NewBaseCollection("ll_backup_operations")
		c.Fields.Add(
			singleRelation("company", companies.Id, false),
			singleRelation("requester", users.Id, true),
			&core.SelectField{Name: "kind", Required: true, Values: []string{"export", "restore"}, MaxSelect: 1},
			&core.SelectField{Name: "state", Required: true, Values: []string{"preview", "pending", "running", "ready", "completed", "failed", "cancelled", "expired"}, MaxSelect: 1},
			&core.TextField{Name: "work_id", Max: 15},
			&core.TextField{Name: "capability", Max: 64},
			&core.TextField{Name: "archive", Max: 128},
			&core.TextField{Name: "archive_sha256", Max: 64},
			&core.TextField{Name: "failure", Max: 512},
			&core.DateField{Name: "expires_at"},
			&core.JSONField{Name: "preview", MaxSize: 4096},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		c.AddIndex("idx_ll_backup_company", false, "company, kind, created", "")
		c.AddIndex("idx_ll_backup_requester", false, "requester, kind, created", "")
		return app.Save(c)
	}, func(app core.App) error {
		return deleteCollectionIfPresent(app, "ll_backup_operations")
	})
}
