package oauth

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

type addressLimiter struct {
	mu     sync.Mutex
	window time.Time
	counts map[string]int
	total  int
}

func (l *addressLimiter) allow(address string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	window := now.Truncate(time.Minute)
	if l.window != window {
		l.window, l.total, l.counts = window, 0, make(map[string]int)
	}
	if l.total >= 300 || l.counts[address] >= 20 {
		return false
	}
	l.total++
	l.counts[address]++
	return true
}

func (s *Service) register(e *core.RequestEvent) error {
	// RealIP honours the trusted proxy settings, like the API limiter, so
	// clients behind the reverse proxy don't share one budget.
	if !s.registration.allow(e.RealIP(), time.Now()) {
		e.Response.Header().Set("Retry-After", "60")
		return oauthError(e, http.StatusTooManyRequests, "temporarily_unavailable")
	}
	raw, status := parseRequest(e, "application/json")
	if status != http.StatusOK {
		return oauthError(e, status, "invalid_client_metadata")
	}
	var request struct {
		Name          string   `json:"client_name"`
		Redirects     []string `json:"redirect_uris"`
		AuthMethod    string   `json:"token_endpoint_auth_method"`
		GrantTypes    []string `json:"grant_types"`
		ResponseTypes []string `json:"response_types"`
		Scope         string   `json:"scope"`
	}
	if json.Unmarshal(raw, &request) != nil {
		return oauthError(e, http.StatusBadRequest, "invalid_client_metadata")
	}
	request.Name = strings.TrimSpace(request.Name)
	if request.Name == "" {
		request.Name = "MCP client"
	}
	if utf8.RuneCountInString(request.Name) > 100 || strings.ContainsFunc(request.Name, unicode.IsControl) ||
		(request.AuthMethod != "" && request.AuthMethod != "none") ||
		(len(request.ResponseTypes) > 0 && !slices.Equal(request.ResponseTypes, []string{"code"})) ||
		(len(request.GrantTypes) > 0 && !slices.Contains(request.GrantTypes, "authorization_code")) {
		return oauthError(e, http.StatusBadRequest, "invalid_client_metadata")
	}
	for _, grant := range request.GrantTypes {
		if grant != "authorization_code" && grant != "refresh_token" {
			return oauthError(e, http.StatusBadRequest, "invalid_client_metadata")
		}
	}
	for _, scope := range strings.Fields(request.Scope) {
		if scope != readScope && scope != writeScope {
			return oauthError(e, http.StatusBadRequest, "invalid_client_metadata")
		}
	}
	if len(request.Redirects) == 0 || len(request.Redirects) > 8 {
		return oauthError(e, http.StatusBadRequest, "invalid_redirect_uri")
	}
	base := issuer(e.App)
	allowed := redirectOrigins(base)
	seen := make(map[string]bool)
	for _, raw := range request.Redirects {
		if !validRedirect(raw, base, allowed) || seen[raw] {
			return oauthError(e, http.StatusBadRequest, "invalid_redirect_uri")
		}
		seen[raw] = true
	}
	col, err := e.App.FindCollectionByNameOrId(clients)
	if err != nil {
		return oauthError(e, http.StatusInternalServerError, "server_error")
	}
	client := core.NewRecord(col)
	client.Set("name", request.Name)
	client.Set("redirect_uris", request.Redirects)
	if err := e.App.Save(client); err != nil {
		return oauthError(e, http.StatusInternalServerError, "server_error")
	}
	return e.JSON(http.StatusCreated, map[string]any{
		"client_id": client.Id, "client_name": request.Name, "redirect_uris": request.Redirects,
		"token_endpoint_auth_method": "none", "grant_types": []string{"authorization_code", "refresh_token"},
		"response_types": []string{"code"}, "client_id_issued_at": client.GetDateTime("created").Time().Unix(),
	})
}

func redirectOrigins(base string) []string {
	raw, set := os.LookupEnv("MCP_REDIRECT_DOMAINS")
	if !set {
		raw = "https://claude.ai,https://claude.com"
	}
	var allowed []string
	for domain := range strings.SplitSeq(raw, ",") {
		parsed, err := url.Parse(strings.TrimSpace(domain))
		if err == nil && parsed.Host != "" && parsed.User == nil && parsed.Fragment == "" && parsed.RawQuery == "" &&
			(parsed.Path == "" || parsed.Path == "/") && (parsed.Scheme == "https" || parsed.Scheme == "http") {
			origin := parsed.Scheme + "://" + parsed.Host
			// A callback to this service could put an OAuth code in the
			// general website request log.
			if !strings.EqualFold(origin, base) {
				allowed = append(allowed, origin)
			}
		}
	}
	return allowed
}

func validRedirect(raw, base string, allowed []string) bool {
	if len(raw) > 1024 || (!strings.HasPrefix(raw, "https://") && !strings.HasPrefix(raw, "http://")) ||
		strings.ContainsAny(raw, "\\#") || strings.ContainsFunc(raw, unicode.IsControl) {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Opaque != "" {
		return false
	}
	if !slices.Contains(allowed, u.Scheme+"://"+u.Host) && !isLoopbackRedirect(u, base) {
		return false
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return false
	}
	for _, key := range []string{"code", "state", "error", "error_description"} {
		if q.Has(key) {
			return false
		}
	}
	return true
}

func isLoopbackHost(host string) bool {
	return host == "127.0.0.1" || host == "::1" || host == "localhost"
}

func effectiveHTTPPort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	return "80"
}

// isLoopbackRedirect accepts RFC 8252 native-app loopback callbacks over HTTP
// (127.0.0.1, [::1], or localhost on any valid port) while still rejecting a
// callback that targets this server's own local origin.
func isLoopbackRedirect(u *url.URL, base string) bool {
	if u.Scheme != "http" {
		return false
	}
	host := u.Hostname()
	if !isLoopbackHost(host) {
		return false
	}
	canonicalHost := host
	if host == "::1" {
		canonicalHost = "[::1]"
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
			return false
		}
		canonicalHost += ":" + port
	}
	if u.Host != canonicalHost {
		return false
	}
	if baseURL, err := url.Parse(base); err == nil && strings.EqualFold(baseURL.Scheme, "http") &&
		isLoopbackHost(strings.ToLower(baseURL.Hostname())) && effectiveHTTPPort(u) == effectiveHTTPPort(baseURL) {
		return false
	}
	return true
}

// matchesRegisteredRedirect checks exact redirect URI equality first, then
// allows RFC 8252 §7.3 dynamic ports for registered IP-literal loopback URIs
// (http://127.0.0.1 and http://[::1]), matching fosite's own check.
func matchesRegisteredRedirect(requested string, registered []string) bool {
	if slices.Contains(registered, requested) {
		return true
	}
	req, err := url.Parse(requested)
	if err != nil || req.Scheme != "http" {
		return false
	}
	host := req.Hostname()
	if host != "127.0.0.1" && host != "::1" {
		return false
	}
	for _, candidate := range registered {
		reg, err := url.Parse(candidate)
		if err != nil {
			continue
		}
		if reg.Scheme == "http" && reg.Hostname() == host && reg.Path == req.Path && reg.RawQuery == req.RawQuery {
			return true
		}
	}
	return false
}
