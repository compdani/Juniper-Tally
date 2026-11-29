package postingtest

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/reporting"
)

func TestParityRowsCompaniesPickerAndHome(t *testing.T) {
	e := newParityEnv(t)
	// The multi-company member's current company starts empty.
	e.multi.Set("current_company", "")
	if err := e.app.Save(e.multi); err != nil {
		t.Fatal(err)
	}

	t.Run("web.companies.picker", func(t *testing.T) {
		e.t = t
		var list struct {
			Companies []struct {
				ID        string `json:"id"`
				Slug      string `json:"slug"`
				Name      string `json:"name"`
				Role      string `json:"role"`
				IsCurrent bool   `json:"is_current"`
			} `json:"companies"`
		}
		e.json(http.MethodGet, "/api/lineledger/settings/companies", "", e.multiTok, http.StatusOK, &list)
		if len(list.Companies) != 2 {
			t.Fatalf("memberships = %+v", list.Companies)
		}
		slugs := map[string]bool{}
		for _, company := range list.Companies {
			slugs[company.Slug] = true
		}
		if !slugs["parity-co"] || !slugs["other-parity"] {
			t.Fatalf("picker companies = %+v", list.Companies)
		}
		e.do(http.MethodGet, "/api/lineledger/settings/companies", "", "", http.StatusUnauthorized)
		// A member of one company sees only that company.
		e.json(http.MethodGet, "/api/lineledger/settings/companies", "", e.ownerTok, http.StatusOK, &list)
		if len(list.Companies) != 1 || list.Companies[0].Slug != "parity-co" {
			t.Fatalf("single-company memberships = %+v", list.Companies)
		}
	})

	t.Run("web.home", func(t *testing.T) {
		e.t = t
		var switched struct {
			Next        string `json:"next"`
			CompanySlug string `json:"company_slug"`
		}
		e.json(http.MethodPost, "/api/lineledger/companies/other-parity/switch", `{"from":"parity-co"}`, e.multiTok, http.StatusOK, &switched)
		if switched.Next != "/other-parity/dashboard" {
			t.Fatalf("switch = %+v", switched)
		}
		user, err := e.app.FindRecordById("users", e.multi.Id)
		if err != nil {
			t.Fatal(err)
		}
		if user.GetString("current_company") != e.other.Id {
			t.Fatalf("current_company = %q", user.GetString("current_company"))
		}
		// The switch event records both slugs.
		event, err := e.app.FindFirstRecordByFilter("security_events",
			"event = {:event} && user = {:user}", dbx.Params{"event": auth.EventCompanySwitched, "user": e.multi.Id})
		if err != nil {
			t.Fatal(err)
		}
		var metadata map[string]any
		if err := event.UnmarshalJSONField("metadata", &metadata); err != nil {
			t.Fatal(err)
		}
		if metadata["from_company_slug"] != "parity-co" || metadata["to_company_slug"] != "other-parity" {
			t.Fatalf("switch metadata = %+v", metadata)
		}
		// A non-member cannot switch to the company.
		e.do(http.MethodPost, "/api/lineledger/companies/other-parity/switch", `{}`, e.ownerTok, http.StatusNotFound)
	})
}

func TestParityRowsInvitationsAccept(t *testing.T) {
	e := newParityEnv(t)
	invitee := e.record("users", map[string]any{
		"name": "Invited Person", "email": "invited@example.test", "password": "Password!12345",
		"verified": true, "active": true,
	})
	created, err := auth.CreateInvitation(e.app, auth.CreateInvitationInput{
		CompanyID: e.company.Id, Email: "invited@example.test", Role: auth.RoleAdmin,
		InvitedBy: e.owner.Id, TTL: 24 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	token := created.PlainToken
	inviteeToken, err := invitee.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}

	t.Run("web.invitations.accept", func(t *testing.T) {
		e.t = t
		var preview struct {
			CompanyName string `json:"company_name"`
			CompanySlug string `json:"company_slug"`
			Email       string `json:"email"`
			Role        string `json:"role"`
		}
		e.json(http.MethodGet, "/api/lineledger/invitations/"+token, "", "", http.StatusOK, &preview)
		if preview.CompanyName != "Parity Co" || preview.CompanySlug != "parity-co" ||
			preview.Email != "invited@example.test" || preview.Role != "admin" {
			t.Fatalf("preview = %+v", preview)
		}
		e.do(http.MethodGet, "/api/lineledger/invitations/not-a-token", "", "", http.StatusNotFound)
		e.do(http.MethodPost, "/api/lineledger/invitations/"+token+"/accept", "", "", http.StatusUnauthorized)
		var accepted struct {
			CompanySlug string `json:"company_slug"`
			Role        string `json:"role"`
		}
		e.json(http.MethodPost, "/api/lineledger/invitations/"+token+"/accept", "", inviteeToken, http.StatusOK, &accepted)
		if accepted.CompanySlug != "parity-co" || accepted.Role != "admin" {
			t.Fatalf("accept = %+v", accepted)
		}
		members, err := e.app.FindRecordsByFilter("company_members",
			"company = {:company} && user = {:user}", "", 0, 0, dbx.Params{"company": e.company.Id, "user": invitee.Id})
		if err != nil || len(members) != 1 || members[0].GetString("role") != "admin" {
			t.Fatalf("membership after accept = %d %v", len(members), err)
		}
		// The preview now reports the accepted state; a second accept is refused.
		var acceptedPreview struct {
			Accepted bool `json:"accepted"`
		}
		e.json(http.MethodGet, "/api/lineledger/invitations/"+token, "", "", http.StatusOK, &acceptedPreview)
		if !acceptedPreview.Accepted {
			t.Fatalf("preview after accept = %+v", acceptedPreview)
		}
		e.do(http.MethodPost, "/api/lineledger/invitations/"+token+"/accept", "", inviteeToken, http.StatusUnprocessableEntity)
	})
}

func TestParityRowsAccountsIndex(t *testing.T) {
	t.Run("web.accounts.index", func(t *testing.T) {
		e := newParityEnv(t)
		post := func(date string, debit, credit int64, cents ledger.Cents) {
			t.Helper()
			actor, err := e.policy.ResolvePrincipal(e.app, e.owner)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.service.V1CreateJournalEntry(t.Context(), actor, e.company.Id, ledger.V1JournalSaveInput{
				Post: true, EntryDate: date,
				Lines: []ledger.V1JournalLineInput{{AccountID: debit, DebitCents: cents}, {AccountID: credit, CreditCents: cents}},
			}); err != nil {
				t.Fatal(err)
			}
		}
		post("2026-05-01", 1000, 4000, 12500)
		var page struct {
			Items []struct {
				ID            int64  `json:"id"`
				Code          string `json:"code"`
				Name          string `json:"name"`
				Type          string `json:"type"`
				NormalBalance string `json:"normal_balance"`
				BalanceCents  int64  `json:"balance_cents"`
				Active        bool   `json:"active"`
			} `json:"items"`
			NextAfter *int64 `json:"next_after"`
		}
		e.json(http.MethodGet, e.base("parity-co")+"/accounts?limit=2", "", e.accountingTok, http.StatusOK, &page)
		if len(page.Items) != 2 || page.Items[0].ID != 1000 || page.Items[0].BalanceCents != 12500 ||
			page.Items[1].ID != 1010 || page.NextAfter == nil || *page.NextAfter != 1010 {
			t.Fatalf("account page = %+v", page)
		}
		e.json(http.MethodGet, e.base("parity-co")+"/accounts?after=1010&limit=2", "", e.accountingTok, http.StatusOK, &page)
		if len(page.Items) != 2 || page.Items[0].ID != 1100 {
			t.Fatalf("account cursor page = %+v", page.Items)
		}
		e.do(http.MethodGet, e.base("parity-co")+"/accounts?limit=101", "", e.accountingTok, http.StatusBadRequest)
		e.do(http.MethodGet, e.base("parity-co")+"/accounts", "", e.reportsTok, http.StatusForbidden)
		e.do(http.MethodGet, e.base("other-parity")+"/accounts", "", e.ownerTok, http.StatusNotFound)

	})
}

func TestParityRowsPaymentTerms(t *testing.T) {
	e := newParityEnv(t)
	_, listsTok := e.member(e.company, "Parity Lists", "parity-lists@example.test", auth.RoleCustom, []string{string(auth.SectionLists)})
	base := e.base("parity-co") + "/reference-lists/payment-terms"
	t.Run("web.lists.payment-terms", func(t *testing.T) {
		e.t = t
		var created struct {
			Data struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
				Days int64  `json:"days"`
			} `json:"data"`
		}
		e.json(http.MethodPost, base, `{"name":"Net 30","days":30,"is_active":true}`, listsTok, http.StatusCreated, &created)
		if created.Data.ID == 0 || created.Data.Name != "Net 30" || created.Data.Days != 30 {
			t.Fatalf("payment term = %+v", created)
		}
		var list struct {
			Items []struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
				Days int64  `json:"days"`
			} `json:"items"`
		}
		e.json(http.MethodGet, base, "", listsTok, http.StatusOK, &list)
		if len(list.Items) == 0 || list.Items[len(list.Items)-1].Name != "Net 30" {
			t.Fatalf("payment terms = %+v", list.Items)
		}
		e.do(http.MethodPost, base, `{"name":"","days":0}`, listsTok, http.StatusUnprocessableEntity)
		e.do(http.MethodPost, base, `{"name":"Too long","days":366}`, listsTok, http.StatusUnprocessableEntity)
		e.do(http.MethodPost, base, `{"name":"Role","days":1}`, e.customersTok, http.StatusForbidden)
		e.do(http.MethodGet, e.base("other-parity")+"/reference-lists/payment-terms", "", listsTok, http.StatusNotFound)
	})
}

func TestParityRowsMigrationImport(t *testing.T) {
	t.Run("web.migration.import", func(t *testing.T) {
		e := newParityEnv(t)
		base := e.base("parity-co") + "/import-from-quickbooks"
		var run struct {
			ID             string `json:"id"`
			CurrentStep    int    `json:"current_step"`
			Mode           string `json:"mode"`
			ConversionDate string `json:"conversion_date"`
		}
		e.json(http.MethodGet, base+"/run?mode=opening_balance&conversion_date=2026-01-01", "", e.ownerTok, http.StatusOK, &run)
		if run.ID == "" || run.Mode != "opening_balance" || run.ConversionDate != "2026-01-01" {
			t.Fatalf("wizard run = %+v", run)
		}
		var updated struct {
			ID          string `json:"id"`
			CurrentStep int    `json:"current_step"`
		}
		e.json(http.MethodPatch, base+"/run/setup", `{"mode":"opening_balance","conversion_date":"2026-01-02"}`, e.ownerTok, http.StatusOK, &updated)
		if updated.ID != run.ID {
			t.Fatalf("wizard setup = %+v", updated)
		}
		e.do(http.MethodGet, base+"/run", "", e.reportsTok, http.StatusForbidden)
		e.do(http.MethodGet, e.base("other-parity")+"/import-from-quickbooks/run", "", e.ownerTok, http.StatusNotFound)

	})
}

func TestParityRowsCustomerStatement(t *testing.T) {
	t.Run("web.customers.statement", func(t *testing.T) {
		e := newParityEnv(t)
		inv := e.createInvoice(t, "STMT-1", "2026-01-10", 4000, 10000, 0)
		e.do(http.MethodPost, fmt.Sprintf("%s/invoices/%d/actions/post", e.base("parity-co"), inv.ID), "", e.ownerTok, http.StatusOK)
		inv2 := e.createInvoice(t, "STMT-2", "2026-03-05", 4000, 4000, 0)
		e.do(http.MethodPost, fmt.Sprintf("%s/invoices/%d/actions/post", e.base("parity-co"), inv2.ID), "", e.ownerTok, http.StatusOK)

		var result reporting.Result
		e.json(http.MethodGet, e.base("parity-co")+"/reports/contact-statement/6001?kind=ar&type=open-invoices&start=2026-02-01&end=2026-04-30",
			"", e.ownerTok, http.StatusOK, &result)
		if len(result.Tables) != 1 {
			t.Fatalf("statement tables = %+v", result)
		}
		rows := result.Tables[0].Rows
		if len(rows) != 2 || rows[0].Values["type"] != "forward" || rows[0].Values["balance"] != float64(10000) {
			t.Fatalf("statement rows = %+v", rows)
		}
		if result.Tables[0].Totals["total_due"] != float64(14000) || result.Tables[0].Totals["balance_forward"] != float64(10000) {
			t.Fatalf("statement totals = %+v", result.Tables[0].Totals)
		}
		e.do(http.MethodGet, e.base("parity-co")+"/reports/contact-statement/6001?kind=ar&type=open-invoices", "", e.reportsTok, http.StatusOK)
		// The statement currently sits behind Reports, not Customers.
		e.do(http.MethodGet, e.base("parity-co")+"/reports/contact-statement/6001?kind=ar&type=open-invoices", "", e.customersTok, http.StatusForbidden)
		e.do(http.MethodGet, e.base("other-parity")+"/reports/contact-statement/6001?kind=ar&type=open-invoices", "", e.ownerTok, http.StatusNotFound)

	})
}
