package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Staff session registry. PocketBase auth tokens are stateless: the token key
// rotation used by logout-all invalidates every device at once. This registry
// records each staff sign-in by a one-way fingerprint of its bearer token so the
// security screen can list devices and revoke one of them. Revocation is
// enforced on every request by auth.SessionRevocationGuard, never by deleting
// another user's row.
func init() {
	m.Register(createStaffSessions, dropStaffSessions)
}

func createStaffSessions(app core.App) error {
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}

	col := core.NewBaseCollection("staff_sessions")
	col.Fields.Add(
		singleRelation("user", users.Id, true),
		&core.TextField{Name: "token_fingerprint", Required: true, Max: 64, Pattern: "^[0-9a-f]{64}$"},
		&core.TextField{Name: "user_agent", Max: 500},
		&core.TextField{Name: "ip", Max: 100},
		&core.DateField{Name: "last_seen"},
		&core.DateField{Name: "revoked_at"},
		singleRelation("revoked_by_user", users.Id, false),
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_staff_sessions_fingerprint", true, "`token_fingerprint`", "")
	col.AddIndex("idx_staff_sessions_user_revoked", false, "`user`, `revoked_at`", "")
	if err := app.Save(col); err != nil {
		return err
	}
	return nil
}

func dropStaffSessions(app core.App) error {
	return deleteCollectionIfPresent(app, "staff_sessions")
}
