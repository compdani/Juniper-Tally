package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		col := core.NewBaseCollection("ll_staff_auth_limits")
		col.Fields.Add(
			&core.TextField{Name: "bucket", Required: true, Min: 64, Max: 64},
			&core.NumberField{Name: "attempts", OnlyInt: true, Required: true},
			&core.DateField{Name: "expires_at", Required: true},
		)
		col.AddIndex("idx_ll_staff_auth_limits_bucket", true, "bucket", "")
		col.AddIndex("idx_ll_staff_auth_limits_expiry", false, "expires_at", "")
		return app.Save(col)
	}, func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("ll_staff_auth_limits")
		if err != nil {
			return err
		}
		return app.Delete(col)
	})
}
