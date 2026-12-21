package admin_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/compdani/lineledger/internal/auth"
)

func TestSupportTicketIgnoresStaleCurrentCompany(t *testing.T) {
	env := newEnv(t)
	foreign := env.save("companies", map[string]any{
		"name": "Foreign Co", "slug": "foreign", "active": true, "currency_code": "USD",
		"timezone": "UTC", "fiscal_year_start_month": 1, "setup_completed_at": time.Now().UTC(),
		"address_country": "US",
	})
	user, token := env.staff("Stale", "stale@example.test", false, true)
	env.member(env.company, user, auth.RoleOwner, nil)
	user.Set("current_company", foreign.Id)
	if err := env.app.Save(user); err != nil {
		t.Fatal(err)
	}
	payload := env.expect(http.MethodPost, "/api/lineledger/support",
		`{"subject":"Help","type":"general","body":"Please"}`, token, http.StatusCreated)
	ticket := decode[ticketJSON](t, payload)
	if ticket.CompanyID != "" {
		t.Fatalf("ticket attached a company the user is not a member of: %+v", ticket)
	}
}

func TestSupportDeskRequiresLegalAcceptance(t *testing.T) {
	env := newEnv(t)
	_, token := env.staff("No Legal", "nolegal@example.test", false, true)
	status, _ := env.do(http.MethodPost, "/api/lineledger/support",
		`{"subject":"Help","type":"general","body":"Please"}`, token)
	if status == http.StatusCreated || status < 400 {
		t.Fatalf("support create without legal acceptance answered %d", status)
	}
	if env.count("support_tickets", "1 = 1") != 0 {
		t.Fatal("a ticket was created without legal acceptance")
	}
}

func TestSupportCreateAndReplyAreRateLimited(t *testing.T) {
	env := newEnv(t)
	var ticketID string
	for i := 0; i < 5; i++ {
		payload := env.expect(http.MethodPost, "/api/lineledger/support",
			`{"subject":"Help","type":"general","body":"Please"}`, env.ownerTk, http.StatusCreated)
		ticketID = decode[ticketJSON](t, payload).ID
	}
	env.expect(http.MethodPost, "/api/lineledger/support",
		`{"subject":"Help","type":"general","body":"Please"}`, env.ownerTk, http.StatusTooManyRequests)

	// Replies share the message window: 5 opening messages + 15 replies.
	for i := 0; i < 15; i++ {
		env.expect(http.MethodPost, "/api/lineledger/support/"+ticketID+"/reply", `{"body":"more"}`, env.ownerTk, http.StatusOK)
	}
	env.expect(http.MethodPost, "/api/lineledger/support/"+ticketID+"/reply", `{"body":"more"}`, env.ownerTk, http.StatusTooManyRequests)
}
