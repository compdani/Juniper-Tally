package web

import (
	"fmt"
	"net/http"
	"strconv"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
)

func registerPayrollFilingRoutes(r *router.Router[*core.RequestEvent], policy *access.Access, service *ledger.Service, base string) {
	r.PUT(base+"/filing-settings", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionPayroll)
		if err != nil {
			return err
		}
		var input ledger.PayrollFilingSettings
		if err := decodeStrictJSON(e, &input); err != nil {
			return err
		}
		if err := service.SavePayrollFilingSettings(e.Request.Context(), tenant.Principal, tenant.Company.Id, input); err != nil {
			return documentAPIError(e, err)
		}
		return e.NoContent(http.StatusNoContent)
	})
	for _, kind := range []string{"t4", "rl1"} {
		path := base + "/reports/" + kind
		r.GET(path, func(e *core.RequestEvent) error {
			tenant, year, err := authorizePayrollFilingYear(e, policy)
			if err != nil {
				return err
			}
			report, err := service.PayrollSlips(e.Request.Context(), tenant.Principal, tenant.Company.Id, kind, year)
			if err != nil {
				return documentAPIError(e, err)
			}
			return e.JSON(http.StatusOK, report)
		})
		r.GET(path+".xml", func(e *core.RequestEvent) error {
			tenant, year, err := authorizePayrollFilingYear(e, policy)
			if err != nil {
				return err
			}
			data, err := service.PayrollSlipXML(e.Request.Context(), tenant.Principal, tenant.Company.Id, kind, year)
			if err != nil {
				return documentAPIError(e, err)
			}
			return payrollXMLAttachment(e, fmt.Sprintf("%s-%d.xml", kind, year), data)
		})
		for action, finalized := range map[string]bool{"finalize": true, "unlock": false} {
			r.POST(path+"/actions/"+action, func(e *core.RequestEvent) error {
				tenant, year, err := authorizePayrollFilingYear(e, policy)
				if err != nil {
					return err
				}
				if err := service.SetPayrollSlipsFinalized(e.Request.Context(), tenant.Principal, tenant.Company.Id, kind, year, finalized); err != nil {
					return documentAPIError(e, err)
				}
				return e.NoContent(http.StatusNoContent)
			})
		}
	}
	for _, export := range []bool{false, true} {
		path := base + "/reports/roe"
		if export {
			path += ".xml"
		}
		r.GET(path, func(e *core.RequestEvent) error {
			tenant, err := authorizeSectionRoute(e, policy, auth.SectionPayroll)
			if err != nil {
				return err
			}
			params := e.Request.URL.Query()
			id, err := positivePublicID(params.Get("contact_id"))
			if err != nil {
				return e.BadRequestError("Specify an employee.", nil)
			}
			report, data, err := service.PayrollROE(e.Request.Context(), tenant.Principal, tenant.Company.Id, id, params.Get("last_day"), params.Get("reason"), export)
			if err != nil {
				return documentAPIError(e, err)
			}
			if export {
				return payrollXMLAttachment(e, fmt.Sprintf("roe-%d.xml", id), data)
			}
			return e.JSON(http.StatusOK, report)
		})
	}
}

func authorizePayrollFilingYear(e *core.RequestEvent, policy *access.Access) (*access.AuthorizedTenant, int, error) {
	tenant, err := authorizeSectionRoute(e, policy, auth.SectionPayroll)
	if err != nil {
		return nil, 0, err
	}
	year, err := strconv.Atoi(e.Request.URL.Query().Get("year"))
	if err != nil {
		return nil, 0, e.BadRequestError("Specify a tax year.", nil)
	}
	return tenant, year, nil
}

func payrollXMLAttachment(e *core.RequestEvent, filename string, data []byte) error {
	e.Response.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	return e.Blob(http.StatusOK, "application/xml; charset=utf-8", data)
}
