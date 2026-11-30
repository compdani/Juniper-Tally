package postingtest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/documents"
	"github.com/compdani/lineledger/internal/insights"
	"github.com/compdani/lineledger/internal/web"
)

// pageSections is Laravel's Section::forRouteName for each page of the Vue
// router, by longest route name prefix. An empty list means every member.
var pageSections = map[string][]auth.Section{
	"documents": {auth.SectionDocuments}, "inbox": {auth.SectionInbox}, "insights": {}, "staff-home": {},
	"settings":             {auth.SectionSettings},
	"settings-other-names": {auth.SectionLists}, "settings-lists": {auth.SectionLists}, "settings-membership-levels": {auth.SectionLists}, "form-styles": {auth.SectionLists},
	"customer": {auth.SectionCustomers}, "vendors": {auth.SectionVendors}, "employees": {auth.SectionEmployees},
	"accounting": {auth.SectionAccounting}, "journal-entry-templates": {auth.SectionAccounting}, "recurring-journal": {auth.SectionAccounting},
	"quickbooks-import": {auth.SectionSettings, auth.SectionAccounting},
	"banking":           {auth.SectionBanking}, "cheques": {auth.SectionBanking}, "deposits": {auth.SectionBanking},
	"inventory": {auth.SectionInventory}, "recurring": {auth.SectionCustomers},
	"payroll": {auth.SectionPayroll}, "time-": {auth.SectionPayroll}, "pay-runs": {auth.SectionPayroll},
	"tax-returns": {auth.SectionReports}, "budgets": {auth.SectionReports}, "report": {auth.SectionReports},
	"report-payroll-register": {auth.SectionPayroll}, "report-stock-history": {auth.SectionInventory},
	"reminders": {auth.SectionCustomers}, "sales": {auth.SectionCustomers}, "receipts": {auth.SectionCustomers}, "credit-memos": {auth.SectionCustomers},
	"members": {auth.SectionCustomers}, "estimates": {auth.SectionCustomers}, "invoice-templates": {auth.SectionCustomers},
	"donations": {auth.SectionFundraising}, "grants": {auth.SectionFundraising},
	"purchases": {auth.SectionVendors}, "purchase-orders": {auth.SectionVendors}, "vendor-credits": {auth.SectionVendors}, "expenses": {auth.SectionVendors},
	"reimbursements": {auth.SectionEmployees},
	// Laravel has no combined contacts page; any of its three sections opens it.
	"contacts": {auth.SectionCustomers},
	// These also need a permission that only owners and administrators have.
	"opening-balances": nil, "settings-backup": nil, "settings-company": nil,
	"combined": {auth.SectionReports},
}

// Every request a page makes must work for a member with only that page's
// section. web/src/router/pageRequests.test.ts records the requests.
func TestPageRequestsNeedOnlyThePageSection(t *testing.T) {
	data, err := os.ReadFile("../../../web/src/router/pageRequests.json")
	if err != nil {
		t.Fatal(err)
	}
	var pages map[string][]string
	if err := json.Unmarshal(data, &pages); err != nil {
		t.Fatal(err)
	}
	e := newParityEnv(t)
	r := e.router
	documentService := documents.New(e.app, e.policy, e.service, documents.Config{})
	web.RegisterAttachmentRoutes(r, e.policy)
	web.RegisterDocumentRoutes(r, e.policy, documentService)
	web.RegisterInboxRoutes(r, e.policy, documentService)
	web.RegisterInboxEmailSettingsRoutes(r, e.policy, documentService)
	web.RegisterCompanyCurrencySettingsRoutes(r, e.policy, e.service)
	web.RegisterFundraisingRoutes(r, e.policy, e.service)
	web.RegisterMembershipRoutes(r, e.policy, e.service)
	web.RegisterBankingReviewRoutes(r, e.policy, e.service)
	web.RegisterBankStatementLineOpenBillRoutes(r, e.policy, e.service)
	web.RegisterOpeningBalanceRoutes(r, e.policy, e.service)
	web.RegisterQuickBooksControlAccounts(r, e.policy, e.service)
	insights.RegisterRoutes(r, e.policy, insights.New(e.app))
	handler, err := r.BuildMux()
	if err != nil {
		t.Fatal(err)
	}
	mux := handler.(*http.ServeMux)
	for _, feature := range []string{"features_fundraising", "features_membership", "features_funds"} {
		e.company.Set(feature, true)
	}
	e.company.Set("organization_type", "non_profit")
	if err := e.app.Save(e.company); err != nil {
		t.Fatal(err)
	}
	tokens := map[string]string{}
	member := func(sections []auth.Section) string {
		names := make([]string, len(sections))
		for i, section := range sections {
			names[i] = string(section)
		}
		key := strings.Join(names, "-")
		if tokens[key] == "" {
			_, token := e.member(e.company, "Page "+key, "page-"+key+"@example.test", auth.RoleCustom, names)
			recordCompanyStepUp(t, e.app, token)
			tokens[key] = token
		}
		return tokens[key]
	}
	count := 0
	for page, requests := range pages {
		prefix := ""
		for candidate := range pageSections {
			if strings.HasPrefix(page, candidate) && len(candidate) > len(prefix) {
				prefix = candidate
			}
		}
		if prefix == "" {
			t.Errorf("page %s has no section here", page)
			continue
		}
		sections := pageSections[prefix]
		if sections == nil {
			continue
		}
		if len(sections) == 0 {
			sections = []auth.Section{auth.SectionInbox}
		}
		token := member(sections)
		for _, path := range requests {
			req := httptest.NewRequest(http.MethodGet, web.APIPrefix+"/companies/parity-co"+path, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			if _, pattern := mux.Handler(req); !strings.Contains(pattern, "{slug}") {
				t.Errorf("%s: GET %s has no route (%q)", page, path, pattern)
				continue
			}
			res := httptest.NewRecorder()
			mux.ServeHTTP(res, req)
			if res.Code == http.StatusForbidden || res.Code == http.StatusUnauthorized || res.Code >= 500 {
				t.Errorf("%s with %v: GET %s = %d %s", page, sections, path, res.Code, res.Body)
			}
			count++
		}
	}
	if count < 400 {
		t.Fatalf("only %d requests were checked", count)
	}
}
