package migrations

import (
	"database/sql"
	"errors"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Admin and support operations (parity lane: site administration and support).
//
// The support desk is deliberately platform-level, not company-owned: a ticket
// belongs to a user and only carries the company they were working in as triage
// context, exactly like Laravel's support_tickets. The collections are locked
// to server-side Go routes; they never hold credentials.
//
// The users collection gains disabled_by (Laravel's disabled attribution) and
// companies gain the payroll override pair. No new table stores a secret: SMTP
// credentials stay in PocketBase's native settings store and are never returned.
func init() {
	m.Register(func(txApp core.App) error {
		users, err := txApp.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}

		if users.Fields.GetByName("disabled_by") == nil {
			users.Fields.Add(&core.TextField{Name: "disabled_by", Max: 255})
			if err := txApp.Save(users); err != nil {
				return err
			}
		}
		if companies.Fields.GetByName("payroll_admin_enabled_at") == nil {
			companies.Fields.Add(&core.DateField{Name: "payroll_admin_enabled_at"})
		}
		if companies.Fields.GetByName("payroll_admin_enabled_by") == nil {
			companies.Fields.Add(&core.TextField{Name: "payroll_admin_enabled_by", Max: 255})
		}
		if err := txApp.Save(companies); err != nil {
			return err
		}

		if err := createSupportTickets(txApp, users, companies); err != nil {
			return err
		}
		if err := createSupportTicketMessages(txApp); err != nil {
			return err
		}
		return nil
	}, func(txApp core.App) error {
		for _, name := range []string{"support_ticket_messages", "support_tickets"} {
			col, err := txApp.FindCollectionByNameOrId(name)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			if err := txApp.Delete(col); err != nil {
				return err
			}
		}
		if users, err := txApp.FindCollectionByNameOrId("users"); err == nil && users != nil {
			users.Fields.RemoveByName("disabled_by")
			if err := txApp.Save(users); err != nil {
				return err
			}
		}
		if companies, err := txApp.FindCollectionByNameOrId("companies"); err == nil && companies != nil {
			companies.Fields.RemoveByName("payroll_admin_enabled_at")
			companies.Fields.RemoveByName("payroll_admin_enabled_by")
			if err := txApp.Save(companies); err != nil {
				return err
			}
		}
		return nil
	})
}

func createSupportTickets(txApp core.App, users, companies *core.Collection) error {
	col := core.NewBaseCollection("support_tickets")
	// Strictly locked (nil) API rules: support reads and writes go through the
	// authenticated Go routes with live ownership checks.
	col.Fields.Add(
		&core.RelationField{Name: "user", CollectionId: users.Id, Required: true, MaxSelect: 1},
		&core.RelationField{Name: "company", CollectionId: companies.Id, Required: false, MaxSelect: 1, CascadeDelete: false},
		&core.TextField{Name: "subject", Required: true, Max: 150},
		&core.TextField{Name: "type", Required: true, Max: 20},
		&core.TextField{Name: "status", Required: true, Max: 20},
		&core.DateField{Name: "last_activity_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_support_tickets_user", false, "`user`, `last_activity_at`", "")
	col.AddIndex("idx_support_tickets_status", false, "`status`, `last_activity_at`", "")
	col.AddIndex("idx_support_tickets_company", false, "`company`", "")
	return txApp.Save(col)
}

func createSupportTicketMessages(txApp core.App) error {
	tickets, err := txApp.FindCollectionByNameOrId("support_tickets")
	if err != nil {
		return err
	}
	users, err := txApp.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	col := core.NewBaseCollection("support_ticket_messages")
	col.Fields.Add(
		&core.RelationField{Name: "support_ticket", CollectionId: tickets.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.RelationField{Name: "user", CollectionId: users.Id, Required: false, MaxSelect: 1, CascadeDelete: false},
		&core.BoolField{Name: "from_admin"},
		&core.TextField{Name: "body", Required: true, Max: 5000},
		&core.DateField{Name: "read_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_support_ticket_messages_ticket", false, "`support_ticket`, `created`", "")
	return txApp.Save(col)
}
