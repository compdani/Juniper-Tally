package web

import (
	"errors"
	"mime"
	"net/http"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
)

func RegisterGIFIExport(r *router.Router[*core.RequestEvent], policy *access.Access, service *ledger.Service, version string) {
	r.GET(APIPrefix+"/companies/{slug}/reports/gifi/export", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionReports)
		if err != nil {
			return err
		}
		query := e.Request.URL.Query()
		file, err := service.ExportGIFI(e.Request.Context(), tenant.Principal, tenant.Company.Id, query.Get("from"), query.Get("to"), version, time.Now())
		if err != nil {
			if errors.Is(err, ledger.ErrGIFIExport) {
				return e.Error(http.StatusUnprocessableEntity, err.Error(), nil)
			}
			return documentAPIError(e, err)
		}
		e.Response.Header().Set("Cache-Control", "no-store")
		e.Response.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Filename}))
		return e.Blob(http.StatusOK, "text/plain; charset=us-ascii", file.Content)
	})
}
