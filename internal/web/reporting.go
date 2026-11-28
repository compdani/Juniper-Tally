package web

import (
	"net/http"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/audit"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/reporting"
)

// RegisterReportingRoutes mounts the Staff Report Center and tabular reports.
func RegisterReportingRoutes(r *router.Router[*core.RequestEvent], policy *access.Access) {
	builders := map[string]reporting.Builder{
		"reports.general-ledger":                     reporting.GeneralLedger,
		"reports.transactions":                       reporting.Transactions,
		"reports.sales-by-customer":                  reporting.SalesSummary("contact"),
		"reports.sales-by-customer-detail":           reporting.SalesCustomerDetail,
		"reports.sales-by-item":                      reporting.SalesSummary("item"),
		"reports.sales-by-rep":                       reporting.SalesSummary("sales_rep"),
		"reports.sales-by-rep-detail":                reporting.SalesRepDetail,
		"reports.purchases-by-vendor":                reporting.PurchaseSummary("contact"),
		"reports.purchases-by-item":                  reporting.PurchaseSummary("item"),
		"reports.income-statement":                   reporting.IncomeStatement,
		"reports.statement-of-operations":            reporting.IncomeStatement,
		"reports.statement-of-changes-in-net-assets": reporting.NetAssetRollForward,
		"reports.profit-insights":                    reporting.ProfitInsights,
		"reports.cash-flow":                          reporting.CashFlow,
		"reports.cash-flow-forecast":                 reporting.CashFlowForecast,
		"reports.cash-on-hand":                       reporting.CashOnHand,
		"reports.budget-vs-actual":                   reporting.BudgetVsActual,
		"reports.budget-overview":                    reporting.BudgetOverview,
		"reports.budget-vs-actual-by-month":          reporting.BudgetVsActualByMonth,
		"reports.ar-aging":                           reporting.Aging(true),
		"reports.ap-aging":                           reporting.Aging(false),
		"reports.open-invoices":                      reporting.OpenDocuments(true),
		"reports.open-bills":                         reporting.OpenDocuments(false),
		"reports.unattributed-ar":                    reporting.UnattributedAR,
		"reports.vendor-activity":                    reporting.VendorActivity,
		"reports.form-1099":                          reporting.Form1099,
		"reports.contact-statement":                  reporting.ContactStatement,
		"reports.inventory-stock-status":             reporting.InventoryStockStatus,
		"reports.sales-tax":                          reporting.SalesTax,
		"reports.account-list":                       reporting.AccountList,
		"reports.audit-log":                          reporting.AuditLog,
		"reports.customer-contact-list":              reporting.ContactList(true),
		"reports.vendor-contact-list":                reporting.ContactList(false),
		"payroll.reports.register":                   reporting.PayrollRegister,
	}
	legacy := reporting.LegacyBuilders(policy)
	for key, builder := range legacy {
		builders[key] = builder
	}
	builders["reports.statement-of-financial-position"] = legacy["reports.balance-sheet"]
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
			case "reports.management", "report-groups.index", "tax-returns.index":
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
		if key == "reports.contact-statement" {
			path = base + "/contact-statement/{contact}"
		}
		if key == "reports.form-1099" {
			path = base + "/1099-summary"
		}
		if key == "payroll.reports.register" {
			path, section = companyBase+"/payroll/reports/register", auth.SectionPayroll
		}
		if key == "reports.inventory-movement" {
			path, section = companyBase+"/inventory/items/{id}/stock-history", auth.SectionInventory
		}
		handle := func(e *core.RequestEvent) error {
			tenant, err := authorizeSectionRoute(e, policy, section)
			if err != nil {
				return err
			}
			query := e.Request.URL.Query()
			if key == "reports.sales-by-rep-detail" {
				query.Set("rep", e.Request.PathValue("rep"))
			}
			if key == "reports.contact-statement" {
				if _, err := positivePublicID(e.Request.PathValue("contact")); err != nil {
					return e.NotFoundError("The requested contact wasn't found.", nil)
				}
				query.Set("contact", e.Request.PathValue("contact"))
			}
			if key == "reports.inventory-movement" {
				query.Set("item", e.Request.PathValue("id"))
			}
			format := e.Request.PathValue("format")
			if format != "" {
				var result reporting.Result
				err := e.App.RunInTransaction(func(tx core.App) error {
					var err error
					result, err = engine.RunInTx(e.Request.Context(), tx, tenant.Principal, tenant.Company.Id, key, query, time.Now(), true)
					return err
				})
				if err != nil {
					return documentAPIError(e, err)
				}
				return sendReportExport(e, format, strings.TrimPrefix(key, "reports."), result)
			}
			result, err := engine.Run(e.Request.Context(), e.App, tenant.Principal, tenant.Company.Id, key, query, time.Now())
			if err != nil {
				return documentAPIError(e, err)
			}
			if key == "reports.form-1099" {
				e.Response.Header().Set("Cache-Control", "no-store")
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
		}
		if legacy[key] == nil {
			r.GET(path, handle)
		}
		r.GET(path+"/export/{format}", handle)
		if key == "reports.inventory-movement" {
			itemHistory := companyBase + "/inventory/items/{id}"
			r.GET(itemHistory, handle)
			r.GET(itemHistory+"/export/{format}", handle)
		}
	}
	registerSavedReportRoutes(r, policy, engine, base)
	registerReportGroupRoutes(r, policy)
	registerBudgetRoutes(r, policy, companyBase)
	registerStatementSectionRoutes(r, policy, base)
	r.GET(base+"/audit-log/verify", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionReports)
		if err != nil {
			return err
		}
		var report audit.Report
		err = e.App.RunInTransaction(func(tx core.App) error {
			if _, _, err := engine.Prepare(tx, tenant.Principal, tenant.Company.Id, "reports.audit-log", nil, time.Now()); err != nil {
				return err
			}
			var err error
			report, err = audit.Verify(tx, tenant.Company.Id)
			return err
		})
		if err != nil {
			return documentAPIError(e, err)
		}
		e.Response.Header().Set("Cache-Control", "no-store")
		return e.JSON(http.StatusOK, report)
	})
}
