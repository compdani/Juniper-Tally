package postingtest

import (
	"net/http"
	"testing"
	"time"

	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/web"
)

// Changing a contact's email ends portal access for the old address.
func TestPortalAccessEndsWhenTheContactEmailChanges(t *testing.T) {
	env := newPortalTestEnv(t)
	auth.Register(env.app)
	company := saveJournalRouteRecord(t, env.app, "companies", map[string]any{
		"name": "Portal Co", "slug": "portal-co", "active": true, "currency_code": "USD", "timezone": "UTC",
		"fiscal_year_start_month": 1, "setup_completed_at": time.Now().UTC(),
	})
	contact := saveJournalRouteRecord(t, env.app, "contacts", map[string]any{
		"company": company.Id, "public_id": 501, "display_name": "Customer A",
		"email": "old@example.test", "is_customer": true, "is_active": true,
	})
	token := enrollPortalToken(t, env.app, auth.AudienceCustomer, company.Id, "501", "old@example.test", "Customer A", env.staff.Id)
	const path = web.APIPrefix + "/portal/customer/portal-co/invoices"
	env.request(t, http.MethodGet, path, "", token, http.StatusOK)

	change := func(email string) {
		t.Helper()
		contact.Set("email", email)
		if err := env.app.Save(contact); err != nil {
			t.Fatal(err)
		}
	}
	change("OLD@example.test")
	env.request(t, http.MethodGet, path, "", token, http.StatusOK)

	change("new@example.test")
	env.request(t, http.MethodGet, path, "", token, http.StatusUnauthorized)
	links, err := env.app.FindAllRecords(auth.CollectionPortalContactLinks)
	if err != nil || len(links) != 1 || links[0].GetDateTime("revoked_at").IsZero() {
		t.Fatalf("links = %v, %v", links, err)
	}
}
