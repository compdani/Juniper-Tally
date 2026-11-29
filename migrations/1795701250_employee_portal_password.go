package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// The employee portal password is stored per company enrollment, on the active
// portal_contact_links row, so the same mailbox can hold a different password
// at each company. The hash is hidden from every API response. Password sign-in
// sessions are bound to the company that issued them through this server-side
// table; an emailed-code session has no row here and keeps its existing access.
func init() {
	m.Register(func(txApp core.App) error {
		links, err := txApp.FindCollectionByNameOrId("portal_contact_links")
		if err != nil {
			return fmt.Errorf("find portal_contact_links collection: %w", err)
		}
		if links.Fields.GetByName("portal_password_hash") == nil {
			links.Fields.Add(&core.TextField{
				Name:   "portal_password_hash",
				Max:    255,
				Hidden: true,
			})
		}
		if err := txApp.Save(links); err != nil {
			return fmt.Errorf("add portal_contact_links.portal_password_hash: %w", err)
		}

		if err := createPortalPasswordSessionsCollection(txApp); err != nil {
			return fmt.Errorf("create ll_portal_password_sessions collection: %w", err)
		}

		return nil
	}, func(txApp core.App) error {
		if col, err := txApp.FindCollectionByNameOrId("ll_portal_password_sessions"); err == nil && col != nil {
			if err := txApp.Delete(col); err != nil {
				return fmt.Errorf("delete ll_portal_password_sessions collection: %w", err)
			}
		}

		if links, err := txApp.FindCollectionByNameOrId("portal_contact_links"); err == nil && links != nil {
			links.Fields.RemoveByName("portal_password_hash")
			if err := txApp.Save(links); err != nil {
				return fmt.Errorf("remove portal_contact_links.portal_password_hash: %w", err)
			}
		}

		return nil
	})
}

func createPortalPasswordSessionsCollection(txApp core.App) error {
	companies, err := txApp.FindCollectionByNameOrId("companies")
	if err != nil {
		return err
	}

	col := core.NewBaseCollection("ll_portal_password_sessions")
	// Strictly locked (nil): server-issued password sessions. The session hash
	// is a bearer credential handle and is never returned by an API.
	col.Fields.Add(
		&core.SelectField{
			Name:      "audience",
			Values:    []string{"customer", "employee"},
			Required:  true,
			MaxSelect: 1,
		},
		&core.TextField{
			Name:     "account_id",
			Required: true,
			Max:      64,
		},
		&core.RelationField{
			Name:         "company",
			CollectionId: companies.Id,
			Required:     true,
			MaxSelect:    1,
		},
		&core.TextField{
			Name:     "session_hash",
			Required: true,
			Hidden:   true,
			Max:      128,
		},
		&core.DateField{
			Name:     "expires_at",
			Required: true,
		},
		&core.AutodateField{
			Name:     "created",
			OnCreate: true,
		},
		&core.AutodateField{
			Name:     "updated",
			OnCreate: true,
			OnUpdate: true,
		},
	)

	col.AddIndex("idx_ll_portal_password_sessions_hash", true, "`session_hash`", "")
	col.AddIndex("idx_ll_portal_password_sessions_account", false, "`audience`, `account_id`", "")
	col.AddIndex("idx_ll_portal_password_sessions_expires", false, "`expires_at`", "")

	return txApp.Save(col)
}
