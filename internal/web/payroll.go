package web

import (
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
)

// RegisterPayrollRoutes mounts Work Item 37 employee payroll profile and pay
// run endpoints under SectionPayroll authorization.
func RegisterPayrollRoutes(r *router.Router[*core.RequestEvent], policy *access.Access, service *ledger.Service) {
	base := APIPrefix + "/companies/{slug}/payroll"

	r.POST(base+"/profiles", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionPayroll)
		if err != nil {
			return err
		}
		var input ledger.EmployeePayrollProfileInput
		if err := decodeStrictJSON(e, &input); err != nil {
			return err
		}
		res, err := service.SaveEmployeePayrollProfile(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusOK, res)
	})

	r.GET(base+"/pay-runs", func(e *core.RequestEvent) error {
		return listSubledgerDocs(e, policy, auth.SectionPayroll, ledger.CollectionPayRuns, "pay_run_no,pay_frequency,period_start,period_end,pay_date,status,gross_cents,employee_deductions_cents,net_cents,employer_contributions_cents,updated")
	})

	r.POST(base+"/pay-runs", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionPayroll)
		if err != nil {
			return err
		}
		var input ledger.PayRunInput
		if err := decodeStrictJSON(e, &input); err != nil {
			return err
		}
		res, err := service.CreateAndCalculatePayRun(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusCreated, res)
	})

	r.POST(base+"/pay-runs/{id}/actions/{action}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionPayroll)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested pay run wasn't found.", nil)
		}
		switch e.Request.PathValue("action") {
		case "post":
			var accts ledger.PayRunPostingAccounts
			if err := decodeStrictJSON(e, &accts); err != nil {
				return err
			}
			res, err := service.PostPayRun(e.Request.Context(), tenant.Principal, tenant.Company.Id, id, accts)
			if err != nil {
				return documentAPIError(e, err)
			}
			return e.JSON(http.StatusOK, res)
		case "void":
			res, err := service.VoidPayRun(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
			if err != nil {
				return documentAPIError(e, err)
			}
			return e.JSON(http.StatusOK, res)
		default:
			return e.NotFoundError("The requested pay run action wasn't found.", nil)
		}
	})
}
