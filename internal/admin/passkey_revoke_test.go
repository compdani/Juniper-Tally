package admin_test

import (
	"fmt"
	"net/http"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"github.com/compdani/lineledger/internal/admin"
)

func seedPasskey(t *testing.T, app core.App, user *core.Record, n int) {
	t.Helper()
	pk := core.NewPasskey(app)
	pk.SetCollectionRef(user.Collection().Id)
	pk.SetRecordRef(user.Id)
	pk.SetName(fmt.Sprintf("key %d", n))
	pk.SetCredentialId([]byte(fmt.Sprintf("%s-cred-%d", user.Id, n)))
	pk.SetCredential([]byte(`{"id":"x"}`))
	if err := app.Save(pk); err != nil {
		t.Fatalf("seed passkey: %v", err)
	}
	session := core.NewPasskeySession(app)
	session.SetCollectionRef(user.Collection().Id)
	session.SetRecordRef(user.Id)
	session.SetKind(core.PasskeySessionKindRegistration)
	session.SetData([]byte(`{"challenge":"abc"}`))
	if err := app.Save(session); err != nil {
		t.Fatalf("seed passkey session: %v", err)
	}
}

func passkeyRows(t *testing.T, app core.App, collection, userID string) int {
	t.Helper()
	var n int
	if err := app.DB().NewQuery("SELECT COUNT(*) FROM " + collection + " WHERE recordRef = {:id}").
		Bind(map[string]any{"id": userID}).Row(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func assertNoPasskeys(t *testing.T, app core.App, userID string) {
	t.Helper()
	if n := passkeyRows(t, app, core.CollectionNamePasskeys, userID); n != 0 {
		t.Fatalf("%d passkeys survived", n)
	}
	if n := passkeyRows(t, app, core.CollectionNamePasskeySessions, userID); n != 0 {
		t.Fatalf("%d passkey sessions survived", n)
	}
}

func TestAdminResetTwoFactorRevokesPasskeys(t *testing.T) {
	env := newEnv(t)
	target, targetTk := env.staff("Terry", "terry.pk@example.test", false, true)
	target.Set("two_factor_enrolled_at", "2026-01-01 00:00:00.000Z")
	if err := env.app.Save(target); err != nil {
		t.Fatal(err)
	}
	other, _ := env.staff("Other", "other.pk@example.test", false, true)
	seedPasskey(t, env.app, target, 1)
	seedPasskey(t, env.app, target, 2)
	seedPasskey(t, env.app, other, 1)

	env.expect(http.MethodPost, "/api/lineledger/admin/users/"+target.Id+"/reset-two-factor", "", env.adminTk, http.StatusOK)
	assertNoPasskeys(t, env.app, target.Id)
	if passkeyRows(t, env.app, core.CollectionNamePasskeys, other.Id) != 1 {
		t.Fatal("another user's passkey was removed")
	}
	live := env.find("users", target.Id)
	if !live.GetDateTime("two_factor_enrolled_at").IsZero() {
		t.Fatal("two-factor enrollment survived the reset")
	}
	if status, _ := env.do(http.MethodGet, "/api/lineledger/support", "", targetTk); status != http.StatusUnauthorized {
		t.Fatalf("pre-reset session answered %d", status)
	}
}

func TestAdminDisableRevokesPasskeys(t *testing.T) {
	env := newEnv(t)
	target, _ := env.staff("Dana", "dana.pk@example.test", false, true)
	seedPasskey(t, env.app, target, 1)
	env.expect(http.MethodPost, "/api/lineledger/admin/users/"+target.Id+"/disable", `{"reason":""}`, env.adminTk, http.StatusOK)
	assertNoPasskeys(t, env.app, target.Id)
}

func TestProvisionRevokesSquatterPasskeys(t *testing.T) {
	env := newEnv(t)
	env.admin.Set("site_admin", false)
	if err := env.app.Save(env.admin); err != nil {
		t.Fatal(err)
	}
	squatter, _ := env.staff("Squatter", "ops.pk@example.test", false, false)
	seedPasskey(t, env.app, squatter, 1)
	if _, err := admin.ProvisionFirstSiteAdmin(env.app, admin.ProvisionInput{Name: "Ops", Email: "ops.pk@example.test", Password: "Operator-Chosen-9!"}); err != nil {
		t.Fatal(err)
	}
	assertNoPasskeys(t, env.app, squatter.Id)
}
