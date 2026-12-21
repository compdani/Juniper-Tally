package oauth

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRegistrationLimitsAndRedirectOrigins(t *testing.T) {
	t.Setenv("MCP_REDIRECT_DOMAINS", "https://connector.example,https://books.example,*")
	const base = "https://books.example"
	allowed := redirectOrigins(base)
	for _, raw := range []string{
		"https://connector.example.evil.test/callback", "https://connector.example@evil.test/callback",
		"https://connector.example/callback#hash", "https://connector.example/callback?code=chosen",
		"https://books.example/login", "HTTPS://connector.example/callback",
		"https://127.0.0.1:54321/callback", "https://localhost:54321/callback", "https://[::1]:54321/callback",
		"http://127.0.0.2:54321/callback", "http://0.0.0.0:54321/callback",
		"http://localhost.evil.test:54321/callback", "http://sub.localhost:54321/callback",
		"http://LOCALHOST:54321/callback", "http://localhost./callback",
		"http://127.0.0.1:/callback", "http://127.0.0.1:0/callback", "http://127.0.0.1:08080/callback",
		"http://127.0.0.1:70000/callback", "http://user@127.0.0.1:54321/callback",
		"http://127.0.0.1:54321/callback#frag", "http://127.0.0.1:54321/callback?code=abc",
	} {
		if validRedirect(raw, base, allowed) {
			t.Fatalf("Unexpected allowed callback: %s", raw)
		}
	}
	for _, raw := range []string{
		"https://connector.example/callback?client=one",
		"http://127.0.0.1/callback",
		"http://127.0.0.1:54321/callback",
		"http://[::1]/callback",
		"http://[::1]:54321/callback",
		"http://localhost/callback",
		"http://localhost:54321/callback?client=cli",
	} {
		if !validRedirect(raw, base, allowed) {
			t.Fatalf("Expected allowed callback was rejected: %s", raw)
		}
	}

	// When the service itself runs on loopback, callbacks to its own port are rejected.
	const localBase = "http://127.0.0.1:8090"
	localAllowed := redirectOrigins(localBase)
	for _, self := range []string{
		"http://127.0.0.1:8090/callback",
		"http://localhost:8090/callback",
		"http://[::1]:8090/callback",
	} {
		if validRedirect(self, localBase, localAllowed) {
			t.Fatalf("Self loopback callback was allowed: %s", self)
		}
	}
	if !validRedirect("http://127.0.0.1:54321/callback", localBase, localAllowed) {
		t.Fatal("Distinct loopback port was rejected on local server")
	}

	// RFC 8252 dynamic port matching for IP-literal loopback registrations.
	if !matchesRegisteredRedirect("http://127.0.0.1:54321/callback", []string{"http://127.0.0.1/callback"}) {
		t.Fatal("Dynamic port did not match registered 127.0.0.1 callback")
	}
	if !matchesRegisteredRedirect("http://[::1]:54321/callback", []string{"http://[::1]/callback"}) {
		t.Fatal("Dynamic port did not match registered [::1] callback")
	}
	if matchesRegisteredRedirect("http://127.0.0.1:54321/other", []string{"http://127.0.0.1/callback"}) {
		t.Fatal("Mismatched loopback path was accepted")
	}
	if matchesRegisteredRedirect("http://localhost:54321/callback", []string{"http://localhost:12345/callback"}) {
		t.Fatal("Different port for localhost should require exact match")
	}

	var limiter addressLimiter
	var accepted atomic.Int32
	var wg sync.WaitGroup
	now := time.Date(2026, time.November, 28, 0, 0, 0, 0, time.UTC)
	for range 80 {
		wg.Go(func() {
			if limiter.allow("192.0.2.10", now) {
				accepted.Add(1)
			}
		})
	}
	wg.Wait()
	if got := accepted.Load(); got != 20 {
		t.Fatalf("concurrent registration count = %d, want 20", got)
	}
	if !limiter.allow("192.0.2.11", now) || !limiter.allow("192.0.2.10", now.Add(time.Minute)) {
		t.Fatal("rate limiter did not scope and expire a window")
	}
}
