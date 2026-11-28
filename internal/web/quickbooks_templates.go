package web

import (
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/quickbooks"
)

// RegisterQuickBooksTemplates mounts the CSV downloads used by both import modes.
func RegisterQuickBooksTemplates(r *router.Router[*core.RequestEvent], policy *access.Access) {
	r.GET(APIPrefix+"/companies/{slug}/import-from-quickbooks/templates/{step}", func(e *core.RequestEvent) error {
		e.Response.Header().Set("Cache-Control", "no-store")
		actor, err := policy.AuthenticateRequest(e.App, e)
		if err != nil {
			return access.ToAPIError(e, err)
		}
		if _, err := policy.AuthorizeCompanyBySlug(e.App, actor, e.Request.PathValue("slug"), access.CompanyAuthOptions{
			AllSections:          []auth.Section{auth.SectionSettings},
			AllowIncompleteSetup: true,
		}); err != nil {
			return access.ToAPIError(e, err)
		}
		filename, content, ok := quickbooks.DownloadTemplate(e.Request.PathValue("step"))
		if !ok {
			return e.NotFoundError("No template for this step.", nil)
		}
		e.Response.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
		return e.Blob(http.StatusOK, "text/csv; charset=UTF-8", content)
	})
}
