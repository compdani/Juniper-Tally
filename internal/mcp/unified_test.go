package mcp

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/auth"
)

func (f *testMCP) listedToolNames(path, token string) []string {
	f.t.Helper()
	w := f.request(http.MethodPost, path, token, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, nil, http.StatusOK)
	var reply struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
		f.t.Fatal(err)
	}
	names := make([]string, 0, len(reply.Result.Tools))
	for _, entry := range reply.Result.Tools {
		names = append(names, entry.Name)
	}
	return names
}

func (o *oauthFixture) approveWithScopes(user string, query url.Values, wantScopes []string) string {
	o.t.Helper()
	w := o.request(http.MethodGet, "/oauth/authorize?"+query.Encode(), "", "", nil, http.StatusSeeOther)
	consent, err := url.Parse(w.Header().Get("Location"))
	if err != nil || consent.Path != "/oauth/consent" || consent.Fragment == "" {
		o.t.Fatal("missing OAuth consent redirect")
	}
	rawQuery, err := base64.RawURLEncoding.DecodeString(consent.Fragment)
	if err != nil {
		o.t.Fatal("invalid OAuth consent data")
	}
	base := map[string]any{"request": string(rawQuery)}
	preview := o.json(http.MethodPost, "/api/lineledger/oauth/consent", user, base, http.StatusOK)
	rawScopes, _ := preview["scopes"].([]any)
	gotScopes := make([]string, 0, len(rawScopes))
	for _, item := range rawScopes {
		gotScopes = append(gotScopes, item.(string))
	}
	if !slices.Equal(gotScopes, wantScopes) {
		o.t.Fatalf("preview scopes = %v, want %v", gotScopes, wantScopes)
	}
	record, err := o.app.FindAuthRecordByToken(user, core.TokenTypeAuth)
	if err != nil {
		o.t.Fatal(err)
	}
	if err := auth.ConfirmStaffPassword(o.app, record, "Fixture!12345", user); err != nil {
		o.t.Fatal(err)
	}
	base["decision"], base["consent_token"] = "allow", preview["consent_token"]
	confirmed := o.json(http.MethodPost, "/api/lineledger/oauth/consent", user, base, http.StatusOK)
	callback, err := url.Parse(confirmed["redirect"].(string))
	if err != nil || callback.Query().Get("state") != query.Get("state") || callback.Query().Get("code") == "" {
		o.t.Fatalf("invalid OAuth callback: %v", confirmed)
	}
	return callback.Query().Get("code")
}

func TestUnifiedAPIKeyMCP(t *testing.T) {
	f := newTestMCP(t)
	fullKey := f.credential(10, []string{"*"}, time.Time{}, time.Time{})
	readOnlyKey := f.credential(11, []string{"accounting:read"}, time.Time{}, time.Time{})
	invoiceWriteKey := f.credential(12, []string{"invoices:write"}, time.Time{}, time.Time{})

	w := f.request(http.MethodPost, UnifiedPath, fullKey, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`, nil, http.StatusOK)
	if !strings.Contains(w.Body.String(), `"LineLedger Business"`) {
		t.Fatalf("unexpected initialize reply: %s", w.Body.String())
	}

	// With server and company writes disabled, only read tools are listed.
	t.Setenv("MCP_WRITE_ENABLED", "false")
	names := f.listedToolNames(UnifiedPath, fullKey)
	if len(names) != 20 || slices.Contains(names, "propose-journal-entry-tool") || slices.Contains(names, "confirm-proposal-tool") {
		t.Fatalf("unexpected read-only tool list (%d): %v", len(names), names)
	}
	if res := f.call(UnifiedPath, fullKey, "company-profile-tool", nil); res.IsError || !strings.Contains(res.Content[0].Text, "First Company") {
		t.Fatalf("unified read failed: %+v", res)
	}
	actionAccounts(f, f.company.Id, 3001)
	journalArgs := map[string]any{
		"entry_date": companyToday(f.company).Format(time.DateOnly),
		"lines":      []map[string]any{{"account_id": 3001, "debit": 1}, {"account_id": 3002, "credit": 1}},
	}
	assertActionError(t, f.call(UnifiedPath, fullKey, "propose-journal-entry-tool", journalArgs), "disabled on this server")

	// Enable writes on server and company.
	t.Setenv("MCP_WRITE_ENABLED", "true")
	setCompanyWrites(t, f, true)

	fullNames := f.listedToolNames(UnifiedPath, fullKey)
	if len(fullNames) != 25 || !slices.Contains(fullNames, "propose-journal-entry-tool") || !slices.Contains(fullNames, "confirm-proposal-tool") {
		t.Fatalf("expected 25 tools for full key, got %d: %v", len(fullNames), fullNames)
	}
	// Verify MCP tool annotations distinguish read-only tools from write tools.
	listResp := f.request(http.MethodPost, UnifiedPath, fullKey, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, nil, http.StatusOK)
	var annotated struct {
		Result struct {
			Tools []struct {
				Name        string           `json:"name"`
				Annotations *toolAnnotations `json:"annotations"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(listResp.Body.Bytes(), &annotated); err != nil {
		t.Fatal(err)
	}
	for _, entry := range annotated.Result.Tools {
		if entry.Annotations == nil {
			t.Fatalf("tool %s missing MCP annotations", entry.Name)
		}
		isWrite := strings.HasPrefix(entry.Name, "propose-") || entry.Name == "confirm-proposal-tool"
		if entry.Annotations.ReadOnlyHint == isWrite {
			t.Fatalf("tool %s readOnlyHint = %v, want %v", entry.Name, entry.Annotations.ReadOnlyHint, !isWrite)
		}
	}
	readOnlyNames := f.listedToolNames(UnifiedPath, readOnlyKey)
	if len(readOnlyNames) != 20 || slices.Contains(readOnlyNames, "confirm-proposal-tool") {
		t.Fatalf("expected 20 tools for read-only key, got %d: %v", len(readOnlyNames), readOnlyNames)
	}
	invoiceNames := f.listedToolNames(UnifiedPath, invoiceWriteKey)
	if !slices.Contains(invoiceNames, "propose-invoice-tool") || !slices.Contains(invoiceNames, "confirm-proposal-tool") ||
		slices.Contains(invoiceNames, "propose-bill-tool") || slices.Contains(invoiceNames, "propose-journal-entry-tool") {
		t.Fatalf("unexpected write tools for invoice-only key: %v", invoiceNames)
	}

	// Propose and confirm through the unified endpoint.
	proposal := f.call(UnifiedPath, fullKey, "propose-journal-entry-tool", journalArgs)
	token := proposedToken(t, proposal)
	if confirmed := f.call(UnifiedPath, fullKey, "confirm-proposal-tool", map[string]any{"token": token}); confirmed.IsError {
		t.Fatalf("unified confirm failed: %+v", confirmed)
	}
}

func TestUnifiedOAuthMCP(t *testing.T) {
	o := newOAuthFixture(t)
	path := UnifiedPath + "/first"
	metadataPath := "/.well-known/oauth-protected-resource" + path

	// Unauthenticated challenge points to unified protected-resource metadata.
	challenge := o.request(http.MethodPost, path, "", "", nil, http.StatusUnauthorized)
	if !strings.Contains(challenge.Header().Get("WWW-Authenticate"), "https://books.test"+metadataPath) {
		t.Fatalf("missing unified resource_metadata header: %s", challenge.Header().Get("WWW-Authenticate"))
	}

	// Reserved API-key paths without a company slug are not protected resources.
	o.request(http.MethodGet, "/.well-known/oauth-protected-resource/mcp/business", "", "", nil, http.StatusNotFound)
	o.request(http.MethodGet, "/.well-known/oauth-protected-resource/mcp/business-actions", "", "", nil, http.StatusNotFound)

	// Discovery reflects operator write switch.
	t.Setenv("MCP_WRITE_ENABLED", "false")
	metaOff := o.json(http.MethodGet, metadataPath, "", nil, http.StatusOK)
	if metaOff["resource"] != "https://books.test"+path || len(metaOff["scopes_supported"].([]any)) != 1 || metaOff["scopes_supported"].([]any)[0] != "mcp:read" {
		t.Fatalf("unexpected metadata with writes off: %v", metaOff)
	}

	t.Setenv("MCP_WRITE_ENABLED", "true")
	metaOn := o.json(http.MethodGet, metadataPath, "", nil, http.StatusOK)
	if len(metaOn["scopes_supported"].([]any)) != 2 {
		t.Fatalf("expected read+write scopes in metadata, got: %v", metaOn)
	}

	ownerLogin, _ := o.signIn(o.owner, o.company.Id, auth.RoleOwner, nil)
	reader := o.save("users", map[string]any{
		"name": "Reports Only", "email": "reports@example.test", "password": "Fixture!12345", "verified": true, "active": true,
	})
	readerLogin, _ := o.signIn(reader, o.company.Id, auth.RoleCustom, []auth.Section{auth.SectionReports})
	actionAccounts(o.testMCP, o.company.Id, 3001)
	journalArgs := map[string]any{
		"entry_date": companyToday(o.company).Format(time.DateOnly),
		"lines":      []map[string]any{{"account_id": 3001, "debit": 1}, {"account_id": 3002, "credit": 1}},
	}

	// Company writes off: unified consent gracefully downgrades to mcp:read.
	setCompanyWrites(t, o.testMCP, false)
	qReadOnly := o.authorization(path)
	qReadOnly.Set("scope", "mcp:read mcp:write")
	code := o.approveWithScopes(ownerLogin, qReadOnly, []string{"mcp:read"})
	tokReply := o.form("/oauth/token", o.exchangeForm(code), http.StatusOK)
	readToken := oauthToken(t, tokReply, "access_token")
	if names := o.listedToolNames(path, readToken); len(names) != 20 {
		t.Fatalf("expected 20 tools for downgraded read token, got %d", len(names))
	}
	if denied := o.call(path, readToken, "propose-journal-entry-tool", journalArgs); !denied.IsError || !strings.Contains(denied.Content[0].Text, "does not have permission") {
		t.Fatalf("read-only unified token should be denied write tool: %+v", denied)
	}

	// Company writes on: owner receives read+write and can read, propose, confirm, and refresh.
	setCompanyWrites(t, o.testMCP, true)
	qBoth := o.authorization(path)
	qBoth.Set("scope", "mcp:read mcp:write")
	code = o.approveWithScopes(ownerLogin, qBoth, []string{"mcp:read", "mcp:write"})
	tokReply = o.form("/oauth/token", o.exchangeForm(code), http.StatusOK)
	fullToken := oauthToken(t, tokReply, "access_token")
	refresh := oauthToken(t, tokReply, "refresh_token")

	if names := o.listedToolNames(path, fullToken); len(names) != 25 {
		t.Fatalf("expected 25 tools for unified read+write token, got %d", len(names))
	}
	if profile := o.call(path, fullToken, "company-profile-tool", nil); profile.IsError || !strings.Contains(profile.Content[0].Text, "First Company") {
		t.Fatalf("unified OAuth read failed: %+v", profile)
	}
	proposal := o.call(path, fullToken, "propose-journal-entry-tool", journalArgs)
	propToken := proposedToken(t, proposal)
	if confirmed := o.call(path, fullToken, "confirm-proposal-tool", map[string]any{"token": propToken}); confirmed.IsError {
		t.Fatalf("unified OAuth confirm failed: %+v", confirmed)
	}

	// Token is strictly bound to /mcp/first and rejected on legacy or other-tenant paths.
	for _, other := range []string{QAPath + "/first", ActionsPath + "/first", UnifiedPath + "/foreign", UnifiedPath} {
		o.request(http.MethodPost, other, fullToken, `{"jsonrpc":"2.0","id":1,"method":"ping"}`, nil, http.StatusUnauthorized)
	}

	// Refresh with multi-scope parameter succeeds.
	refreshed := o.form("/oauth/token", url.Values{
		"grant_type": {"refresh_token"}, "client_id": {o.client}, "refresh_token": {refresh}, "scope": {"mcp:read mcp:write"},
	}, http.StatusOK)
	if oauthToken(t, refreshed, "access_token") == "" {
		t.Fatal("missing refreshed access token")
	}

	// Read-only staff user still connects to unified /mcp/first with mcp:read only.
	qReader := o.authorization(path)
	code = o.approveWithScopes(readerLogin, qReader, []string{"mcp:read"})
	readerReply := o.form("/oauth/token", o.exchangeForm(code), http.StatusOK)
	readerToken := oauthToken(t, readerReply, "access_token")
	if names := o.listedToolNames(path, readerToken); len(names) != 20 {
		t.Fatalf("expected 20 tools for reports-only reader, got %d", len(names))
	}
	if tb := o.call(path, readerToken, "trial-balance-tool", nil); tb.IsError {
		t.Fatalf("reports-only reader failed on trial balance: %+v", tb)
	}

	// Explicit mcp:read on unified path stays read-only even for owner with writes enabled.
	qExplicitRead := o.authorization(path)
	qExplicitRead.Set("scope", "mcp:read")
	code = o.approveWithScopes(ownerLogin, qExplicitRead, []string{"mcp:read"})
	explicitReadToken := oauthToken(t, o.form("/oauth/token", o.exchangeForm(code), http.StatusOK), "access_token")
	if names := o.listedToolNames(path, explicitReadToken); len(names) != 20 {
		t.Fatalf("expected 20 tools for explicit mcp:read token, got %d", len(names))
	}
	if denied := o.call(path, explicitReadToken, "propose-journal-entry-tool", journalArgs); !denied.IsError {
		t.Fatalf("explicit mcp:read token should not be allowed to propose writes: %+v", denied)
	}
}
