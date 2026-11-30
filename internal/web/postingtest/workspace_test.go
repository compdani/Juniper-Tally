package postingtest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/editlock"
	"github.com/compdani/lineledger/internal/maintenance"
	"github.com/compdani/lineledger/internal/web"
	_ "github.com/compdani/lineledger/migrations"
)

type workspaceTest struct {
	app     core.App
	handler http.Handler
	company *core.Record
	other   *core.Record
	owner   *core.Record
	ownerTK string
}

func newWorkspaceTest(t *testing.T) workspaceTest {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: migratedTemplate(t)})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ClearBootstrap() })
	app.Settings().Logs.MaxDays = 0
	if err := app.RunAppMigrations(); err != nil {
		t.Fatal(err)
	}
	policy := access.New()
	router, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	web.RegisterWorkspaceRoutes(router, policy)
	web.RegisterGlobalSearchRoute(router, policy)
	web.RegisterReminderRoutes(router, policy)
	handler, err := router.BuildMux()
	if err != nil {
		t.Fatal(err)
	}
	company := saveJournalRouteRecord(t, app, "companies", map[string]any{
		"name": "Workspace Co", "slug": "workspace-co", "active": true, "address_country": "US",
		"currency_code": "USD", "timezone": "UTC", "fiscal_year_start_month": 1,
		"setup_completed_at": time.Now().UTC(),
	})
	other := saveJournalRouteRecord(t, app, "companies", map[string]any{
		"name": "Other Workspace", "slug": "other-workspace", "active": true, "address_country": "US",
		"currency_code": "USD", "timezone": "UTC", "fiscal_year_start_month": 1,
		"setup_completed_at": time.Now().UTC(),
	})
	owner := saveJournalRouteRecord(t, app, "users", map[string]any{
		"name": "Workspace Owner", "email": "workspace-owner@example.test", "password": "Example!12345",
		"verified": true, "active": true,
	})
	saveJournalRouteRecord(t, app, "company_members", map[string]any{
		"company": company.Id, "user": owner.Id, "role": string(auth.RoleOwner), "active": true,
	})
	acceptLegal(t, app, policy, owner.Id)
	token, err := owner.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return workspaceTest{app: app, handler: handler, company: company, other: other, owner: owner, ownerTK: token}
}

func acceptLegal(t *testing.T, app core.App, policy *access.Access, userID string) {
	t.Helper()
	for _, doc := range policy.Options().RequiredLegalDocs {
		saveJournalRouteRecord(t, app, "legal_acceptances", map[string]any{
			"user": userID, "document_key": doc.Key, "version": doc.Version, "accepted_at": time.Now().UTC(),
		})
	}
}

func (env workspaceTest) member(t *testing.T, email string, role auth.CompanyRole, sections []string) (string, *core.Record) {
	t.Helper()
	user := saveJournalRouteRecord(t, env.app, "users", map[string]any{
		"name": email, "email": email, "password": "Example!12345", "verified": true, "active": true,
	})
	fields := map[string]any{
		"company": env.company.Id, "user": user.Id, "role": string(role), "active": true,
	}
	if len(sections) > 0 {
		fields["sections"] = sections
	}
	saveJournalRouteRecord(t, env.app, "company_members", fields)
	for _, doc := range access.New().Options().RequiredLegalDocs {
		saveJournalRouteRecord(t, env.app, "legal_acceptances", map[string]any{
			"user": user.Id, "document_key": doc.Key, "version": doc.Version, "accepted_at": time.Now().UTC(),
		})
	}
	token, err := user.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return token, user
}

func (env workspaceTest) do(t *testing.T, method, path, token string, want int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res := httptest.NewRecorder()
	env.handler.ServeHTTP(res, req)
	if res.Code != want {
		t.Fatalf("%s %s: got %d want %d: %s", method, path, res.Code, want, res.Body)
	}
	return res
}

type dashboardBody struct {
	CurrencyCode string          `json:"currency_code"`
	Sections     map[string]bool `json:"sections"`
	Cash         *struct {
		Cents int64 `json:"cents"`
	} `json:"cash"`
	Receivable *struct {
		Cents int64 `json:"cents"`
	} `json:"accounts_receivable"`
	Payable *struct {
		Cents int64 `json:"cents"`
	} `json:"accounts_payable"`
	Profit *struct {
		YtdNetCents int64 `json:"ytd_net_cents"`
	} `json:"profit"`
	Recent    []map[string]any `json:"recent"`
	Shortcuts []map[string]any `json:"shortcuts"`
}

func TestWorkspaceDashboardGatesWidgetsBySectionAndTenant(t *testing.T) {
	env := newWorkspaceTest(t)
	otherContact := saveJournalRouteRecord(t, env.app, "contacts", map[string]any{
		"company": env.other.Id, "public_id": 1, "display_name": "Foreign Contact", "is_customer": true, "is_active": true,
	})
	_ = otherContact

	base := web.APIPrefix + "/companies/workspace-co/dashboard"
	env.do(t, http.MethodGet, base, "", http.StatusUnauthorized)

	ownerRes := env.do(t, http.MethodGet, base, env.ownerTK, http.StatusOK)
	var owner dashboardBody
	if err := json.Unmarshal(ownerRes.Body.Bytes(), &owner); err != nil {
		t.Fatal(err)
	}
	if owner.CurrencyCode != "USD" || owner.Cash == nil || owner.Receivable == nil || owner.Payable == nil || owner.Profit == nil {
		t.Fatalf("owner dashboard missing widgets: %+v", owner)
	}
	if !owner.Sections["banking"] || !owner.Sections["customers"] || !owner.Sections["vendors"] || !owner.Sections["reports"] {
		t.Fatalf("owner sections = %+v", owner.Sections)
	}

	customerToken, _ := env.member(t, "customer-only@example.test", auth.RoleCustom, []string{"customers"})
	customerRes := env.do(t, http.MethodGet, base, customerToken, http.StatusOK)
	var customer dashboardBody
	if err := json.Unmarshal(customerRes.Body.Bytes(), &customer); err != nil {
		t.Fatal(err)
	}
	if customer.Cash != nil || customer.Payable != nil || customer.Profit != nil {
		t.Fatalf("customer-only member saw inaccessible widgets: %+v", customer)
	}
	if customer.Receivable == nil {
		t.Fatalf("customer-only member lost the receivable widget")
	}
	if customer.Sections["banking"] || customer.Sections["vendors"] || !customer.Sections["customers"] {
		t.Fatalf("customer-only sections = %+v", customer.Sections)
	}
	for _, shortcut := range customer.Shortcuts {
		if shortcut["key"] == "banking" || shortcut["key"] == "bill" {
			t.Fatalf("customer-only shortcut leaked: %+v", shortcut)
		}
	}

	// A member of only the foreign company cannot open this tenant.
	foreignToken, _ := func() (string, *core.Record) {
		user := saveJournalRouteRecord(t, env.app, "users", map[string]any{
			"name": "Foreign Owner", "email": "foreign-owner@example.test", "password": "Example!12345",
			"verified": true, "active": true,
		})
		saveJournalRouteRecord(t, env.app, "company_members", map[string]any{
			"company": env.other.Id, "user": user.Id, "role": string(auth.RoleOwner), "active": true,
		})
		acceptLegal(t, env.app, access.New(), user.Id)
		token, err := user.NewAuthToken()
		if err != nil {
			t.Fatal(err)
		}
		return token, user
	}()
	env.do(t, http.MethodGet, base, foreignToken, http.StatusNotFound)

	// The import banner is dismissed per company and stays dismissed.
	saveJournalRouteRecord(t, env.app, "data_migration_runs", map[string]any{
		"company": env.company.Id, "mode": "opening_balance", "status": "in_progress",
		"current_step": 2, "revision": 1,
	})
	bannerRes := env.do(t, http.MethodGet, base, env.ownerTK, http.StatusOK)
	var banner dashboardBody
	if err := json.Unmarshal(bannerRes.Body.Bytes(), &banner); err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(bannerRes.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if raw["quickbooks_import"] == nil {
		t.Fatal("expected an in-progress import banner")
	}
	env.do(t, http.MethodPost, base+"/actions/dismiss-import-banner", env.ownerTK, http.StatusNoContent)
	dismissed := env.do(t, http.MethodGet, base, env.ownerTK, http.StatusOK)
	raw = map[string]any{}
	if err := json.Unmarshal(dismissed.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if raw["quickbooks_import"] != nil {
		t.Fatal("dismissed import banner returned again")
	}
}

func TestWorkspaceNavigationHidesSections(t *testing.T) {
	env := newWorkspaceTest(t)
	base := web.APIPrefix + "/companies/workspace-co/navigation"
	env.do(t, http.MethodGet, base, "", http.StatusUnauthorized)

	res := env.do(t, http.MethodGet, base, env.ownerTK, http.StatusOK)
	var nav struct {
		Groups []struct {
			Key   string `json:"key"`
			Label string `json:"label"`
			Items []struct {
				Key   string `json:"key"`
				Label string `json:"label"`
				Path  string `json:"path"`
			} `json:"items"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &nav); err != nil {
		t.Fatal(err)
	}
	if len(nav.Groups) == 0 || nav.Groups[0].Key != "banking" || nav.Groups[0].Label != "Banking" {
		t.Fatalf("navigation order = %+v", nav.Groups)
	}
	foundReminders := false
	for _, group := range nav.Groups {
		for _, item := range group.Items {
			if item.Key == "sales.reminders" {
				foundReminders = item.Label == "Payment reminders"
			}
		}
	}
	if !foundReminders {
		t.Fatal("owner navigation is missing the reminders link")
	}

	token, _ := env.member(t, "reports-only@example.test", auth.RoleCustom, []string{"reports"})
	res = env.do(t, http.MethodGet, base, token, http.StatusOK)
	nav.Groups = nil
	if err := json.Unmarshal(res.Body.Bytes(), &nav); err != nil {
		t.Fatal(err)
	}
	if len(nav.Groups) != 1 || nav.Groups[0].Key != "reports" || nav.Groups[0].Label != "Reports" {
		t.Fatalf("reports-only navigation = %+v", nav.Groups)
	}
}

func TestGlobalSearchIsTenantScopedSectionAwareAndCapped(t *testing.T) {
	env := newWorkspaceTest(t)
	base := web.APIPrefix + "/companies/workspace-co/search"

	own := saveJournalRouteRecord(t, env.app, "contacts", map[string]any{
		"company": env.company.Id, "public_id": 11, "display_name": "Needle Customer", "is_customer": true,
		"is_active": true, "email": "needle@own.test",
	})
	_ = own
	saveJournalRouteRecord(t, env.app, "contacts", map[string]any{
		"company": env.other.Id, "public_id": 12, "display_name": "Needle Foreign", "is_customer": true,
		"is_active": true, "email": "needle@foreign.test",
	})
	for i := 1; i <= 7; i++ {
		saveJournalRouteRecord(t, env.app, "invoices", map[string]any{
			"company": env.company.Id, "public_id": 100 + i, "contact": own.Id,
			"invoice_no": "NEEDLE-" + string(rune('A'+i)), "invoice_date": "2026-01-01",
			"due_date": "2026-02-01", "status": "posted", "subtotal_cents": 1000,
			"tax_cents": 0, "total_cents": 1000, "amount_paid_cents": 0,
		})
	}
	saveJournalRouteRecord(t, env.app, "invoices", map[string]any{
		"company": env.company.Id, "public_id": 200, "contact": own.Id,
		"invoice_no": "NEEDLE-DELETED", "invoice_date": "2026-01-01", "due_date": "2026-02-01",
		"status": "posted", "subtotal_cents": 1000, "tax_cents": 0, "total_cents": 1000,
		"amount_paid_cents": 0, "deleted_at": time.Now().UTC(),
	})
	saveJournalRouteRecord(t, env.app, "items", map[string]any{
		"company": env.company.Id, "public_id": 21, "name": "Needle Item", "sku": "NDL-1",
		"type": "service", "is_active": true,
	})
	saveJournalRouteRecord(t, env.app, "accounts", map[string]any{
		"company": env.company.Id, "public_id": 31, "code": "1000", "name": "Needle Cash",
		"type": "asset", "subtype": "bank", "normal_balance": "debit", "is_active": true,
	})

	env.do(t, http.MethodGet, base+"?q=n", env.ownerTK, http.StatusOK)
	res := env.do(t, http.MethodGet, base+"?q=needle", env.ownerTK, http.StatusOK)
	var found struct {
		Groups []struct {
			Key     string `json:"key"`
			Results []struct {
				Label string `json:"label"`
				Path  string `json:"path"`
			} `json:"results"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &found); err != nil {
		t.Fatal(err)
	}
	byKey := map[string]int{}
	labels := []string{}
	for _, group := range found.Groups {
		byKey[group.Key] = len(group.Results)
		for _, result := range group.Results {
			labels = append(labels, result.Label)
			if result.Path == "" {
				t.Fatalf("search result %q has no path", result.Label)
			}
		}
	}
	if byKey["invoices"] != 5 {
		t.Fatalf("invoice search cap = %d, want 5", byKey["invoices"])
	}
	if byKey["contacts"] != 1 || byKey["items"] != 1 || byKey["accounts"] != 1 {
		t.Fatalf("search group counts = %+v", byKey)
	}
	for _, label := range labels {
		if label == "NEEDLE-DELETED" || label == "Needle Foreign" {
			t.Fatalf("search leaked %q", label)
		}
	}

	// Accounts and items are section-gated; the customer-only member sees neither.
	customerToken, _ := env.member(t, "search-customer@example.test", auth.RoleCustom, []string{"customers"})
	res = env.do(t, http.MethodGet, base+"?q=needle", customerToken, http.StatusOK)
	found.Groups = nil
	if err := json.Unmarshal(res.Body.Bytes(), &found); err != nil {
		t.Fatal(err)
	}
	for _, group := range found.Groups {
		if group.Key == "accounts" || group.Key == "items" {
			t.Fatalf("customer-only search leaked group %q", group.Key)
		}
	}
}

func TestGlobalSearchOtherNamesUseReachableDestination(t *testing.T) {
	env := newWorkspaceTest(t)
	for _, company := range []struct {
		id, label string
		publicID  int
	}{
		{env.company.Id, "Almanac Own", 611},
		{env.other.Id, "Almanac Foreign", 612},
	} {
		saveJournalRouteRecord(t, env.app, "contacts", map[string]any{
			"company": company.id, "public_id": company.publicID, "display_name": company.label,
			"is_other_name": true, "is_active": true,
		})
	}
	const path = web.APIPrefix + "/companies/workspace-co/search?q=almanac"
	lists, _ := env.member(t, "other-name-lists@example.test", auth.RoleCustom, []string{"lists"})
	customers, _ := env.member(t, "other-name-customers@example.test", auth.RoleCustom, []string{"customers"})
	for _, tc := range []struct{ token, want string }{
		{env.ownerTK, "/workspace-co/reports/transactions?contact=611&range=all&start=1970-01-01"},
		{lists, "/workspace-co/settings/lists/other-names"},
	} {
		res := env.do(t, http.MethodGet, path, tc.token, http.StatusOK)
		var result struct {
			Groups []struct {
				Results []struct {
					Label string `json:"label"`
					Path  string `json:"path"`
				} `json:"results"`
			} `json:"groups"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if len(result.Groups) != 1 || len(result.Groups[0].Results) != 1 ||
			result.Groups[0].Results[0].Label != "Almanac Own" || result.Groups[0].Results[0].Path != tc.want {
			t.Fatalf("expected only company Other name at %s, got %s", tc.want, res.Body)
		}
	}
	if res := env.do(t, http.MethodGet, path, customers, http.StatusOK); strings.Contains(res.Body.String(), "Almanac") {
		t.Fatalf("customer-only search exposed Other name: %s", res.Body)
	}
}

func TestReminderWorklistSendSnoozeAndOptOut(t *testing.T) {
	env := newWorkspaceTest(t)
	base := web.APIPrefix + "/companies/workspace-co/reminders"

	saveJournalRouteRecord(t, env.app, "contacts", map[string]any{
		"company": env.company.Id, "public_id": 41, "display_name": "Reminder Customer",
		"is_customer": true, "is_active": true, "email": "remind@example.test",
		"reminder_emails_enabled": true,
	})
	saveJournalRouteRecord(t, env.app, "contacts", map[string]any{
		"company": env.company.Id, "public_id": 42, "display_name": "Opted Out Customer",
		"is_customer": true, "is_active": true, "email": "optedout@example.test",
		"reminder_emails_enabled": false,
	})
	invoice := saveJournalRouteRecord(t, env.app, "invoices", map[string]any{
		"company": env.company.Id, "public_id": 51, "contact": contactRecordID(t, env.app, env.company.Id, 41),
		"invoice_no": "INV-REMIND-1", "invoice_date": "2026-01-01", "due_date": "2026-01-02",
		"status": "posted", "subtotal_cents": 25000, "tax_cents": 0, "total_cents": 25000,
		"amount_paid_cents": 0,
	})
	optedOut := saveJournalRouteRecord(t, env.app, "invoices", map[string]any{
		"company": env.company.Id, "public_id": 52, "contact": contactRecordID(t, env.app, env.company.Id, 42),
		"invoice_no": "INV-REMIND-2", "invoice_date": "2026-01-01", "due_date": "2026-01-02",
		"status": "posted", "subtotal_cents": 10000, "tax_cents": 0, "total_cents": 10000,
		"amount_paid_cents": 0,
	})
	saveJournalRouteRecord(t, env.app, "contacts", map[string]any{
		"company": env.other.Id, "public_id": 43, "display_name": "Foreign Reminder Customer",
		"is_customer": true, "is_active": true, "email": "foreign-remind@example.test",
		"reminder_emails_enabled": true,
	})
	otherInvoice := saveJournalRouteRecord(t, env.app, "invoices", map[string]any{
		"company": env.other.Id, "public_id": 61, "contact": contactRecordID(t, env.app, env.other.Id, 43),
		"invoice_no": "FOREIGN-REMIND", "invoice_date": "2026-01-01", "due_date": "2026-01-02",
		"status": "posted", "subtotal_cents": 10000, "tax_cents": 0, "total_cents": 10000,
		"amount_paid_cents": 0,
	})
	invoice.Set("currency_code", "EUR")
	if err := env.app.Save(invoice); err != nil {
		t.Fatal(err)
	}
	if body := env.do(t, http.MethodGet, base, env.ownerTK, http.StatusOK).Body.String(); !strings.Contains(body, "250.00 EUR") {
		t.Fatalf("worklist names the wrong currency: %s", body)
	}
	invoice.Set("currency_code", "")
	if err := env.app.Save(invoice); err != nil {
		t.Fatal(err)
	}
	_ = invoice
	_ = otherInvoice

	res := env.do(t, http.MethodGet, base, env.ownerTK, http.StatusOK)
	var list struct {
		Items []struct {
			InvoiceID      int64  `json:"invoice_id"`
			InvoiceNo      string `json:"invoice_no"`
			ReminderEmails bool   `json:"reminder_emails_enabled"`
			TierID         string `json:"tier_id"`
			Subject        string `json:"subject"`
			Body           string `json:"body"`
		} `json:"items"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].InvoiceNo != "INV-REMIND-1" || !list.Items[0].ReminderEmails || list.Items[0].TierID == "" || !strings.Contains(list.Items[0].Subject, "INV-REMIND-1") || strings.Contains(list.Items[0].Body, ":invoice") {
		t.Fatalf("default worklist = %+v", list.Items)
	}

	optedRes := env.do(t, http.MethodGet, base+"?show_opted_out=true", env.ownerTK, http.StatusOK)
	list.Items = nil
	if err := json.Unmarshal(optedRes.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 2 {
		t.Fatalf("opted-out worklist = %+v", list.Items)
	}

	// Send now queues the existing outbox intent and then drops out of the list.
	sendRes := env.do(t, http.MethodPost, base+"/51/send", env.ownerTK, http.StatusOK)
	var sent struct {
		Queued bool   `json:"queued"`
		TierID string `json:"tier_id"`
	}
	if err := json.Unmarshal(sendRes.Body.Bytes(), &sent); err != nil || !sent.Queued || sent.TierID == "" {
		t.Fatalf("send result = %+v (%v)", sent, err)
	}
	var outbox struct {
		Kind      string `db:"kind"`
		DedupeKey string `db:"dedupe_key"`
		Payload   string `db:"payload"`
	}
	if err := env.app.DB().NewQuery("SELECT kind, dedupe_key, payload FROM ll_outbox WHERE company = {:company}").
		Bind(dbx.Params{"company": env.company.Id}).One(&outbox); err != nil {
		t.Fatal(err)
	}
	if outbox.Kind != maintenance.ReminderEmailKind || outbox.DedupeKey == "" {
		t.Fatalf("outbox intent = %+v", outbox)
	}
	var payload maintenance.ReminderEmail
	if err := json.Unmarshal([]byte(outbox.Payload), &payload); err != nil || !payload.BypassOptIn {
		t.Fatalf("outbox payload = %+v (%v)", payload, err)
	}
	res = env.do(t, http.MethodGet, base, env.ownerTK, http.StatusOK)
	list.Items = nil
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 0 {
		t.Fatalf("queued reminder still listed: %+v", list.Items)
	}

	// Snooze mutes the invoice; the opted-out customer can still be chased.
	env.do(t, http.MethodPost, base+"/52/send", env.ownerTK, http.StatusOK)
	env.do(t, http.MethodPost, base+"/51/snooze", env.ownerTK, http.StatusOK)
	// guardWrite: while a colleague has the customer open, the opt-out is
	// refused and the flag stays as it was.
	customer, err := env.app.FindFirstRecordByFilter("contacts", "company = {:company} && public_id = 42", dbx.Params{"company": env.company.Id})
	if err != nil {
		t.Fatal(err)
	}
	before := customer.GetBool("reminder_emails_enabled")
	colleague := saveJournalRouteRecord(t, env.app, "users", map[string]any{
		"name": "Reminder Colleague", "email": "reminder-colleague@example.test", "password": "Example!12345",
		"verified": true, "active": true,
	})
	saveJournalRouteRecord(t, env.app, "company_members", map[string]any{
		"company": env.company.Id, "user": colleague.Id, "role": string(auth.RoleOwner), "active": true,
	})
	for _, doc := range access.New().Options().RequiredLegalDocs {
		saveJournalRouteRecord(t, env.app, "legal_acceptances", map[string]any{
			"user": colleague.Id, "document_key": doc.Key, "version": doc.Version, "accepted_at": time.Now().UTC(),
		})
	}
	held, err := editlock.New(nil, nil).Acquire(env.app, colleague.Id, env.company.Id, editlock.ResourceContacts, customer.Id, false)
	if err != nil || !held.Acquired {
		t.Fatalf("colleague contact lease = %+v, err=%v", held, err)
	}
	env.do(t, http.MethodPost, base+"/contacts/42/disable", env.ownerTK, http.StatusLocked)
	if customer, err = env.app.FindRecordById("contacts", customer.Id); err != nil || customer.GetBool("reminder_emails_enabled") != before {
		t.Fatalf("locked opt-out changed the flag: %v err=%v", customer, err)
	}
	if err := editlock.New(nil, nil).Release(env.app, colleague.Id, held.Token); err != nil {
		t.Fatal(err)
	}
	env.do(t, http.MethodPost, base+"/contacts/42/disable", env.ownerTK, http.StatusOK)
	res = env.do(t, http.MethodGet, base+"?show_opted_out=true", env.ownerTK, http.StatusOK)
	list.Items = nil
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 0 {
		t.Fatalf("reminders remained after send/snooze/disable: %+v", list.Items)
	}
	record, err := env.app.FindFirstRecordByFilter("invoices", "company = {:company} && public_id = 51",
		dbx.Params{"company": env.company.Id})
	if err != nil || !record.GetBool("reminders_muted") {
		t.Fatalf("snoozed invoice reminders_muted = %v (%v)", record, err)
	}

	// Cross-company invoice ids are invisible to this tenant.
	env.do(t, http.MethodPost, base+"/61/send", env.ownerTK, http.StatusNotFound)
	_ = optedOut

	// A vendor-only member cannot open the worklist at all.
	vendorToken, _ := env.member(t, "vendor-only@example.test", auth.RoleCustom, []string{"vendors"})
	env.do(t, http.MethodGet, base, vendorToken, http.StatusForbidden)
}

func contactRecordID(t *testing.T, app core.App, companyID string, publicID int64) string {
	t.Helper()
	record, err := app.FindFirstRecordByFilter("contacts", "company = {:company} && public_id = {:id}",
		dbx.Params{"company": companyID, "id": publicID})
	if err != nil {
		return ""
	}
	return record.Id
}
