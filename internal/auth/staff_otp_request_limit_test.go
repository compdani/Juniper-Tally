package auth_test

import (
	"net/http"
	"strings"
	"testing"
)

// PocketBase reuses an OTP id once an account has too many recent codes; a
// caller comparing ids could then tell an existing account from a missing
// one. The durable per-email budget stops requests before that point.
func TestStaffRequestOTPPerEmailLimit(t *testing.T) {
	env := newTestEnv(t)
	user := env.createStaff("otp-limit@example.test", true, true)
	request := func(email, ip string) httpRes {
		return env.doWithHeaders(http.MethodPost, "/api/collections/users/request-otp",
			map[string]any{"email": email}, "",
			map[string]string{"X-Forwarded-For": "192.0.2.90, " + ip})
	}
	// Per-email: five in total across clients; the sixth is refused.
	for i, ip := range []string{"192.0.2.20", "192.0.2.20", "192.0.2.20", "192.0.2.21", "192.0.2.22"} {
		expectStatus(t, request(user.Email(), ip), http.StatusOK, "OTP request within budget "+string(rune('1'+i)))
	}
	res := request(strings.ToUpper(user.Email()), "192.0.2.23")
	expectStatus(t, res, http.StatusTooManyRequests, "sixth OTP request for the mailbox")
	if strings.Contains(string(res.body), "otpId") {
		t.Fatalf("rate-limited response leaked an otpId: %s", res.body)
	}

	// Unknown mailboxes are limited identically.
	for i := 0; i < 5; i++ {
		expectStatus(t, request("missing-otp@example.test", "192.0.2.30"), http.StatusOK, "unknown mailbox requests")
	}
	expectStatus(t, request("missing-otp@example.test", "192.0.2.31"), http.StatusTooManyRequests, "unknown mailbox budget")
	// Another mailbox is independent.
	expectStatus(t, request("other-otp@example.test", "192.0.2.20"), http.StatusOK, "independent mailbox")
}
