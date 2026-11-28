package web

import (
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
)

func registerPayrollRemittanceRoutes(r *router.Router[*core.RequestEvent], policy *access.Access, service *ledger.Service, base string) {
	r.GET(base+"/remittances", func(e *core.RequestEvent) error {
		return listPayrollRecords(e, policy, ledger.CollectionPayrollRemittances,
			"agency,frequency,period_start,period_end,due_date,payment_date,status,total_cents,breakdown,reference,notes")
	})
	r.POST(base+"/remittances", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionPayroll)
		if err != nil {
			return err
		}
		var input ledger.PayrollRemittanceInput
		if err := decodeStrictJSON(e, &input); err != nil {
			return err
		}
		result, err := service.RecordPayrollRemittance(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusCreated, result)
	})
	r.POST(base+"/remittances/{id}/actions/void", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionPayroll)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested remittance wasn't found.", nil)
		}
		if err := service.VoidPayrollRemittance(e.Request.Context(), tenant.Principal, tenant.Company.Id, id); err != nil {
			return documentAPIError(e, err)
		}
		return e.NoContent(http.StatusNoContent)
	})
	for report, agency := range map[string]string{"pd7a": "cra", "revenu-quebec": "revenu_quebec", "workers-comp": "workers_comp"} {
		r.GET(base+"/reports/"+report, func(e *core.RequestEvent) error {
			tenant, err := authorizeSectionRoute(e, policy, auth.SectionPayroll)
			if err != nil {
				return err
			}
			params := e.Request.URL.Query()
			summary, err := ledger.PayrollRemittanceSummary(e.App, tenant.Company.Id, agency, params.Get("period_start"), params.Get("period_end"))
			if err != nil {
				return documentAPIError(e, err)
			}
			return e.JSON(http.StatusOK, summary)
		})
	}
	r.PUT(base+"/workers-comp-settings/{province}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionPayroll)
		if err != nil {
			return err
		}
		var input ledger.WorkersCompSetting
		if err := decodeStrictJSON(e, &input); err != nil {
			return err
		}
		if err := service.SaveWorkersCompSetting(e.Request.Context(), tenant.Principal, tenant.Company.Id, e.Request.PathValue("province"), input); err != nil {
			return documentAPIError(e, err)
		}
		return e.NoContent(http.StatusNoContent)
	})
}
