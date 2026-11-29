package web

import (
	"bytes"
	"errors"
	"mime"
	"net/http"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/reporting"
)

// RegisterPayrollRoutes mounts Work Item 37 employee payroll profile and pay
// run endpoints under SectionPayroll authorization.
func RegisterPayrollRoutes(r *router.Router[*core.RequestEvent], policy *access.Access, service *ledger.Service) {
	base := APIPrefix + "/companies/{slug}/payroll"
	registerPayrollRecurringRoutes(r, policy, service, base)
	registerPayrollProfileReadRoutes(r, policy, base)
	registerPayrollTimeRoutes(r, policy, service, base)
	registerEmployeePortalStaffRoutes(r, policy, service)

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
		return listPayrollRecords(e, policy, ledger.CollectionPayRuns, "pay_run_no,pay_frequency,period_start,period_end,pay_date,status,gross_cents,employee_deductions_cents,net_cents,employer_contributions_cents,updated")
	})
	r.GET(base+"/cheques", func(e *core.RequestEvent) error {
		return listPayrollRecords(e, policy, ledger.CollectionPayrollCheques, "cheque_no,cheque_date,status,payee_name,amount_cents")
	})
	r.GET(APIPrefix+"/companies/{slug}/payroll-cheques/{id}/print", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionPayroll)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested payroll cheque wasn't found.", nil)
		}
		var doc reporting.DocumentPDF
		var filename string
		if err := e.App.RunInTransaction(func(tx core.App) error {
			var err error
			doc, filename, err = reporting.PayrollChequeDocument(tx, tenant.Company, id)
			return err
		}); err != nil {
			if errors.Is(err, ledger.ErrDocumentNotFound) {
				return e.NotFoundError("The requested payroll cheque wasn't found.", nil)
			}
			return documentAPIError(e, err)
		}
		var pdf bytes.Buffer
		if err := reporting.PrintDocumentPDF(&pdf, doc); err != nil {
			return e.InternalServerError("The cheque could not be rendered.", err)
		}
		e.Response.Header().Set("Cache-Control", "no-store")
		e.Response.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": filename + ".pdf"}))
		return e.Stream(http.StatusOK, "application/pdf", &pdf)
	})
	r.POST(base+"/cheques/{id}/actions/void", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionPayroll)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested payroll cheque wasn't found.", nil)
		}
		if err := service.VoidPayrollCheque(e.Request.Context(), tenant.Principal, tenant.Company.Id, id); err != nil {
			return documentAPIError(e, err)
		}
		return e.NoContent(http.StatusNoContent)
	})

	r.GET(base+"/pay-runs/{id}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionPayroll)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested pay run wasn't found.", nil)
		}
		result, err := service.PayRunDetail(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusOK, result)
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
		case "issue-cheques":
			var input ledger.IssuePayrollChequesInput
			if err := decodeStrictJSON(e, &input); err != nil {
				return err
			}
			result, err := service.IssuePayrollCheques(e.Request.Context(), tenant.Principal, tenant.Company.Id, id, input)
			if err != nil {
				return documentAPIError(e, err)
			}
			return e.JSON(http.StatusCreated, map[string]any{"items": result})
		case "recalculate":
			var input ledger.PayRunInput
			if err := decodeStrictJSON(e, &input); err != nil {
				return err
			}
			res, err := service.RecalculatePayRun(e.Request.Context(), tenant.Principal, tenant.Company.Id, id, input)
			if err != nil {
				return documentAPIError(e, err)
			}
			return e.JSON(http.StatusOK, res)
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
		case "pull-time-entries":
			res, err := service.PullTimeEntriesIntoPayRun(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
			if err != nil {
				return documentAPIError(e, err)
			}
			return e.JSON(http.StatusOK, res)
		default:
			return e.NotFoundError("The requested pay run action wasn't found.", nil)
		}
	})
}

func listPayrollRecords(e *core.RequestEvent, policy *access.Access, collection, fieldsCSV string) error {
	tenant, err := authorizeSectionRoute(e, policy, auth.SectionPayroll)
	if err != nil {
		return err
	}
	records, err := e.App.FindRecordsByFilter(collection, "company = {:company}", "-public_id", 100, 0, dbx.Params{"company": tenant.Company.Id})
	if err != nil {
		return e.InternalServerError("Couldn't load payroll records.", err)
	}
	fields := strings.Split(fieldsCSV, ",")
	items := make([]map[string]any, 0, len(records))
	for _, record := range records {
		item := map[string]any{"id": record.GetInt64("public_id")}
		for _, name := range fields {
			item[name] = record.Get(name)
		}
		items = append(items, item)
	}
	return e.JSON(http.StatusOK, map[string]any{"items": items})
}
