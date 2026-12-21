package mcp

import (
	"net/http"
	"testing"

	"github.com/compdani/lineledger/internal/auth"
)

func TestOAuthAuditRowsCarryRequestDetailsAndRevokeErrors(t *testing.T) {
	o := newOAuthFixture(t)
	login, _ := o.signIn(o.owner, o.company.Id, auth.RoleOwner, nil)
	code := o.approve(login, o.authorization(QAPath+"/first"))
	o.form("/oauth/token", o.exchangeForm(code), http.StatusOK)

	var authorizedIP string
	if err := o.app.DB().NewQuery("SELECT actor_ip FROM ll_audit_rows WHERE action = 'mcp.oauth_authorized' LIMIT 1").Row(&authorizedIP); err != nil {
		t.Fatal(err)
	}
	if authorizedIP == "" {
		t.Fatal("mcp.oauth_authorized audit row has no request IP")
	}

	withUA := func(r *http.Request) { r.Header.Set("User-Agent", "revoke-test-agent/1.0") }

	// An unauthenticated revoke is a 401.
	o.request(http.MethodDelete, "/api/lineledger/oauth/apps/"+o.client, "not-a-token", "", withUA, http.StatusUnauthorized)

	// A storage failure is a 500, not an authentication error.
	if _, err := o.app.DB().NewQuery("CREATE TRIGGER stop_revoke BEFORE UPDATE ON ll_oauth_refresh_tokens BEGIN SELECT RAISE(ABORT, 'stop'); END").Execute(); err != nil {
		t.Fatal(err)
	}
	o.request(http.MethodDelete, "/api/lineledger/oauth/apps/"+o.client, login, "", withUA, http.StatusInternalServerError)
	if _, err := o.app.DB().NewQuery("DROP TRIGGER stop_revoke").Execute(); err != nil {
		t.Fatal(err)
	}

	o.request(http.MethodDelete, "/api/lineledger/oauth/apps/"+o.client, login, "", withUA, http.StatusNoContent)
	var ip, agent string
	if err := o.app.DB().NewQuery("SELECT actor_ip, actor_user_agent FROM ll_audit_rows WHERE action = 'mcp.oauth_revoked' LIMIT 1").Row(&ip, &agent); err != nil {
		t.Fatal(err)
	}
	if ip == "" || agent != "revoke-test-agent/1.0" {
		t.Fatalf("revoke audit request details = %q / %q", ip, agent)
	}
}
