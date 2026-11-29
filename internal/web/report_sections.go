package web

import (
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/reporting"
)

func registerStatementSectionRoutes(r *router.Router[*core.RequestEvent], policy *access.Access, base string) {
	registerCashFlowActivityRoute(r, policy, base)
	for _, statement := range []string{"income-statement", "balance-sheet", "cash-flow"} {
		path := base + "/" + statement + "/sections"
		for _, method := range []string{http.MethodGet, http.MethodPut} {
			r.Route(method, path, func(e *core.RequestEvent) error {
				tenant, err := authorizeSectionRoute(e, policy, auth.SectionReports)
				if err != nil {
					return err
				}
				var sections []reporting.StatementSection
				if method == http.MethodPut {
					if err := decodeStrictJSON(e, &sections); err != nil {
						return err
					}
				}
				err = e.App.RunInTransaction(func(tx core.App) error {
					if _, err := policy.AuthorizeInTx(tx, tenant.Principal, tenant.Company.Id, access.CompanyAuthOptions{
						AllowedAudiences: []access.ActorKind{access.ActorStaff}, AllSections: []auth.Section{auth.SectionReports},
					}); err != nil {
						return err
					}
					if method == http.MethodPut {
						if sections == nil {
							sections = []reporting.StatementSection{}
						}
						return reporting.SaveStatementSections(e.Request.Context(), tx, tenant.Company.Id, statement, sections)
					}
					var err error
					sections, err = reporting.StatementSections(tx, tenant.Company.Id, statement)
					return err
				})
				if err != nil {
					return documentAPIError(e, err)
				}
				return e.JSON(http.StatusOK, map[string]any{"items": sections})
			})
		}
	}
}
