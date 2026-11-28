package reporting

import (
	_ "embed"
	"encoding/json"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
)

//go:generate sh -c "php ../../migration/oracles/bin/export-report-catalog.php > catalog.json"
//go:embed catalog.json
var catalogJSON []byte

type Definition struct {
	Key           string   `json:"key"`
	Label         string   `json:"label"`
	Description   string   `json:"description"`
	Icon          string   `json:"icon"`
	Route         string   `json:"route"`
	CompanyScoped bool     `json:"companyScoped"`
	Path          string   `json:"path"`
	URL           string   `json:"url,omitempty"`
	Parameters    []string `json:"parameters,omitempty"`
	Available     bool     `json:"available"`
}

type Category struct {
	Label   string       `json:"label"`
	Reports []Definition `json:"reports"`
}

var catalog = loadCatalog()

func loadCatalog() []Category {
	var categories []Category
	if err := json.Unmarshal(catalogJSON, &categories); err != nil {
		panic(err)
	}
	return categories
}

// Catalog mirrors Laravel's company and user visibility rules. The caller
// supplies the current authorized tenant and determines which APIs are mounted.
func Catalog(app core.App, tenant *access.AuthorizedTenant, apiPrefix string, available func(string) bool) ([]Category, error) {
	result := make([]Category, 0, len(catalog))
	disabled, err := access.DisabledSections(app)
	if err != nil {
		return nil, err
	}
	payroll := tenant.Principal.CanAccessSection(auth.SectionPayroll)
	for _, section := range disabled {
		if section == auth.SectionPayroll {
			payroll = false
			break
		}
	}
	for _, category := range catalog {
		visible := Category{Label: category.Label}
		for _, definition := range category.Reports {
			if !visibleReport(tenant, definition.Key, payroll) {
				continue
			}
			definition.URL = apiPrefix + definition.Path
			if definition.CompanyScoped {
				definition.URL = apiPrefix + "/companies/" + tenant.Company.GetString("slug") + definition.Path
			}
			definition.Parameters = reportParameters(definition.Key)
			definition.Available = available(definition.Key)
			visible.Reports = append(visible.Reports, definition)
		}
		if len(visible.Reports) != 0 {
			result = append(result, visible)
		}
	}
	return result, nil
}

func visibleReport(tenant *access.AuthorizedTenant, key string, payroll bool) bool {
	company := tenant.Company
	country := company.GetString("address_country")
	isCanada := country != "US" && country != "GB"
	org := company.GetString("organization_type")
	switch key {
	case "reports.form-1099":
		return country == "US"
	case "reports.vat-return", "reports.statutory-accounts":
		return country == "GB"
	case "reports.gifi":
		legal := company.GetString("legal_structure")
		return isCanada && (org == "corporation" || org == "non_profit" && (legal == "" || legal == "non_profit_corporation"))
	case "reports.t5013":
		return isCanada && org == "partnership"
	case "reports.t2125":
		return isCanada && org == "sole_proprietorship"
	case "reports.t3010":
		return isCanada && org == "charity" && strings.TrimSpace(company.GetString("charity_registration_number")) != ""
	case "reports.audit-log":
		return tenant.Principal.Role == auth.RoleOwner
	case "reports.inventory-stock-status", "reports.inventory-valuation":
		return company.Collection().Fields.GetByName("features_inventory") == nil || company.GetBool("features_inventory")
	case "reports.open-purchase-orders":
		return company.GetBool("features_purchase_orders")
	case "reports.statement-of-financial-position", "reports.statement-of-operations", "reports.statement-of-changes-in-net-assets":
		return org == "non_profit" || org == "charity" || org == "club"
	case "reports.membership-roster", "reports.membership-revenue-by-level":
		return company.GetBool("features_membership")
	case "reports.donations-by-donor", "reports.grants-summary":
		return company.GetBool("features_fundraising")
	case "reports.donations-by-fund":
		return company.GetBool("features_fundraising") && tracksFunds(company)
	default:
		if strings.HasPrefix(key, "payroll.reports.") {
			return payroll && isCanada && (company.Collection().Fields.GetByName("features_payroll") == nil ||
				company.GetBool("features_payroll") || !company.GetDateTime("payroll_admin_enabled_at").IsZero())
		}
		return true
	}
}

func tracksFunds(company *core.Record) bool {
	return company.GetBool("features_funds") && company.GetString("contribution_method") == "restricted_fund"
}

func reportParameters(key string) []string {
	switch key {
	case "payroll.reports.register":
		return []string{"from", "to"}
	case "reports.income-statement":
		return []string{"start", "end", "range", "compare", "basis", "class", "location", "fund"}
	case "reports.statement-of-operations":
		return []string{"start", "end", "range", "compare", "class", "location", "fund"}
	case "reports.cash-flow", "reports.profit-insights":
		return []string{"start", "end", "range", "compare"}
	case "reports.balance-sheet", "reports.statement-of-financial-position":
		return []string{"as_of", "period", "compare"}
	case "reports.trial-balance":
		return []string{"as_of", "period", "type"}
	case "reports.general-ledger":
		return []string{"start", "end", "account", "class", "location", "page", "per"}
	case "reports.transactions":
		return []string{"start", "end", "range", "account", "contact", "class", "location", "fund", "group", "source", "page"}
	case "reports.sales-by-customer", "reports.purchases-by-vendor":
		return []string{"start", "end", "range", "compare", "class", "location", "contact"}
	case "reports.sales-by-item", "reports.purchases-by-item", "reports.sales-by-rep":
		return []string{"start", "end", "range", "compare", "class", "location"}
	case "reports.sales-by-rep-detail":
		return []string{"start", "end", "range", "compare", "class", "location", "view"}
	case "reports.budget-vs-actual":
		return []string{"start", "end", "range", "budget", "class", "location"}
	case "reports.cash-on-hand":
		return []string{"as_of", "period"}
	case "reports.account-list":
		return []string{"as_of", "period", "inactive", "sort", "dir"}
	case "reports.customer-contact-list", "reports.vendor-contact-list":
		return []string{"inactive", "sort", "dir", "q"}
	case "reports.ar-aging", "reports.ap-aging":
		return []string{"as_of", "period", "view", "sort", "dir", "open_only", "contact"}
	case "reports.open-invoices", "reports.open-bills":
		return []string{"as_of", "period", "sort", "dir"}
	case "reports.sales-by-customer-detail", "reports.gifi", "reports.t5013", "reports.t2125", "reports.statement-of-changes-in-net-assets":
		return []string{"start", "end", "range"}
	case "reports.vendor-activity":
		return []string{"start", "end", "range", "contact", "page"}
	case "reports.unattributed-ar":
		return []string{"q"}
	case "reports.sales-tax":
		return []string{"start", "end", "agency", "bucket"}
	case "reports.inventory-valuation":
		return []string{"as_of"}
	case "reports.contact-statement", "reports.statutory-accounts", "reports.vat-return":
		return []string{"start", "end"}
	case "reports.form-1099", "reports.t3010":
		return []string{"year"}
	default:
		return nil
	}
}
