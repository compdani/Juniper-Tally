package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
	"github.com/compdani/lineledger/internal/audit"
)

func init() {
	m.Register(func(app core.App) error {
		col, err := app.FindCollectionByNameOrId(audit.CollectionAuditRows)
		if err != nil {
			return err
		}
		col.Fields.Add(
			&core.TextField{Name: "actor_ip", Max: 64},
			&core.TextField{Name: "actor_user_agent", Max: 512},
			&core.TextField{Name: "api_key_id", Max: 64},
		)
		if err := dropAuditTriggers(app); err != nil {
			return err
		}
		if err := app.Save(col); err != nil {
			return err
		}
		return createAuditTriggers(app)
	}, func(app core.App) error {
		var hasRequestDetails bool
		err := app.DB().NewQuery(`SELECT EXISTS(SELECT 1 FROM ll_audit_rows
			WHERE actor_ip != '' OR actor_user_agent != '' OR api_key_id != '')`).Row(&hasRequestDetails)
		if err != nil {
			return err
		}
		if hasRequestDetails {
			return fmt.Errorf("cannot remove hash-protected audit request details")
		}
		col, err := app.FindCollectionByNameOrId(audit.CollectionAuditRows)
		if err != nil {
			return err
		}
		if err := dropAuditTriggers(app); err != nil {
			return err
		}
		for _, field := range []string{"actor_ip", "actor_user_agent", "api_key_id"} {
			col.Fields.RemoveByName(field)
		}
		if err := app.Save(col); err != nil {
			return err
		}
		return createAuditTriggers(app)
	})
}
