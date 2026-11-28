package web

import (
	"net/http"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/reporting"
)

// RegisterReportingRoutes mounts the Staff Report Center and tabular reports.
func RegisterReportingRoutes(r *router.Router[*core.RequestEvent], policy *access.Access) {
	builders := map[string]reporting.Builder{
		"reports.general-ledger":           reporting.GeneralLedger,
		"reports.transactions":             reporting.Transactions,
		"reports.sales-by-customer":        reporting.SalesSummary("contact"),
		"reports.sales-by-customer-detail": reporting.SalesCustomerDetail,
		"reports.sales-by-item":            reporting.SalesSummary("item"),
		"reports.sales-by-rep":             reporting.SalesSummary("sales_rep"),
		"reports.sales-by-rep-detail":      reporting.SalesRepDetail,
		"reports.purchases-by-vendor":      reporting.PurchaseSummary("contact"),
		"reports.purchases-by-item":        reporting.PurchaseSummary("item"),
		"reports.income-statement":         reporting.IncomeStatement,
		"reports.cash-flow":                reporting.CashFlow,
		"reports.cash-on-hand":             reporting.CashOnHand,
		"reports.ar-aging":                 reporting.Aging(true),
		"reports.ap-aging":                 reporting.Aging(false),
		"reports.open-invoices":            reporting.OpenDocuments(true),
		"reports.open-bills":               reporting.OpenDocuments(false),
		"reports.inventory-stock-status":   reporting.InventoryStockStatus,
		"reports.sales-tax":                reporting.SalesTax,
		"reports.account-list":             reporting.AccountList,
		"reports.customer-contact-list":    reporting.ContactList(true),
		"reports.vendor-contact-list":      reporting.ContactList(false),
		"payroll.reports.register":         reporting.PayrollRegister,
	}
	engine := reporting.NewEngine(policy, builders)
	companyBase := APIPrefix + "/companies/{slug}"
	base := companyBase + "/reports"
	r.GET(base, func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionReports)
		if err != nil {
			return err
		}
		categories, err := reporting.Catalog(e.App, tenant, APIPrefix, func(key string) bool {
			switch key {
			case "reports.balance-sheet", "reports.trial-balance", "reports.inventory-valuation":
				return true
			default:
				return engine.Available(key)
			}
		})
		if err != nil {
			return access.ToAPIError(e, err)
		}
		return e.JSON(http.StatusOK, map[string]any{"categories": categories})
	})
	for key := range builders {
		path := base + "/" + strings.TrimPrefix(key, "reports.")
		section := auth.SectionReports
		if key == "reports.sales-by-rep-detail" {
			path = base + "/sales-by-rep/{rep}"
		}
		if key == "payroll.reports.register" {
			path, section = companyBase+"/payroll/reports/register", auth.SectionPayroll
		}
		r.GET(path, func(e *core.RequestEvent) error {
			tenant, err := authorizeSectionRoute(e, policy, section)
			if err != nil {
				return err
			}
			query := e.Request.URL.Query()
			if key == "reports.sales-by-rep-detail" {
				query.Set("rep", e.Request.PathValue("rep"))
			}
			result, err := engine.Run(e.Request.Context(), e.App, tenant.Principal, tenant.Company.Id, key, query, time.Now())
			if err != nil {
				return documentAPIError(e, err)
			}
			for _, table := range result.Tables {
				for _, row := range table.Rows {
					for cell, drill := range row.Drills {
						if !strings.HasPrefix(drill.Path, APIPrefix+"/") {
							drill.Path = APIPrefix + drill.Path
							row.Drills[cell] = drill
						}
					}
				}
			}
			return e.JSON(http.StatusOK, result)
		})
	}
}
