package web

import (
	"bytes"
	"mime"
	"net/http"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/reporting"
)

func registerReportPrintRoute(r *router.Router[*core.RequestEvent], policy *access.Access, engine *reporting.Engine, base string) {
	r.GET(base+"/print/{reportKey}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionReports)
		if err != nil {
			return err
		}
		key := e.Request.PathValue("reportKey")
		if !reporting.Printable(key) || !engine.Available(key) {
			return e.NotFoundError("This report is unavailable for printing.", nil)
		}
		query := e.Request.URL.Query()
		var result reporting.Result
		var company string
		err = e.App.RunInTransaction(func(tx core.App) error {
			current, err := tx.FindRecordById("companies", tenant.Company.Id)
			if err != nil {
				return err
			}
			company = current.GetString("name")
			result, err = engine.RunInTx(e.Request.Context(), tx, tenant.Principal, tenant.Company.Id, key, query, time.Now(), true)
			return err
		})
		if err != nil {
			return documentAPIError(e, err)
		}
		var pdf bytes.Buffer
		if err := reporting.PrintPDF(&pdf, company, result); err != nil {
			return err
		}
		name := strings.TrimPrefix(key, "reports.")
		if result.Parameters.AsOf != "" {
			name += "-" + result.Parameters.AsOf
		} else if result.Parameters.Start != "" {
			name += "-" + result.Parameters.Start + "-" + result.Parameters.End
		}
		e.Response.Header().Set("Cache-Control", "no-store")
		e.Response.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name + ".pdf"}))
		return e.Stream(http.StatusOK, "application/pdf", &pdf)
	})
}
