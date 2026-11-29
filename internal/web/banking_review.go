package web

import (
	"net/http"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
)

// RegisterBankingReviewRoutes mounts the For Review queue: committed statement
// lines still awaiting a decision, their inter-account transfer suggestions,
// and the exclude/restore actions.
func RegisterBankingReviewRoutes(r *router.Router[*core.RequestEvent], policy *access.Access, service *ledger.Service) {
	base := APIPrefix + "/companies/{slug}"
	review := base + "/bank-statement-review"

	r.GET(review, func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionBanking)
		if err != nil {
			return err
		}
		var accountID int64
		if raw := strings.TrimSpace(e.Request.URL.Query().Get("account_id")); raw != "" {
			accountID, err = positivePublicID(raw)
			if err != nil {
				return e.BadRequestError("Choose a valid account.", nil)
			}
		}
		lines, err := service.ListReviewBankStatementLines(e.Request.Context(), tenant.Principal, tenant.Company.Id,
			accountID, e.Request.URL.Query().Get("show_excluded") == "1")
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusOK, map[string]any{"items": lines})
	})

	r.GET(review+"/transfer-pairs", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionBanking)
		if err != nil {
			return err
		}
		pairs, err := service.SuggestBankStatementTransfers(e.Request.Context(), tenant.Principal, tenant.Company.Id)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusOK, map[string]any{"items": pairs})
	})

	r.POST(review+"/transfer-pairs", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionBanking)
		if err != nil {
			return err
		}
		var body struct {
			OutID int64 `json:"out_id"`
			InID  int64 `json:"in_id"`
		}
		if err := decodeStrictJSON(e, &body); err != nil {
			return err
		}
		if body.OutID <= 0 || body.InID <= 0 {
			return e.BadRequestError("Choose both legs of the transfer.", nil)
		}
		result, err := service.RecordBankStatementTransferPair(e.Request.Context(), tenant.Principal, tenant.Company.Id, body.OutID, body.InID)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusCreated, result)
	})

	r.POST(base+"/bank-statement-lines/{id}/actions/exclude", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionBanking)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested statement line wasn't found.", nil)
		}
		var body struct {
			Excluded bool `json:"excluded"`
		}
		if err := decodeStrictJSON(e, &body); err != nil {
			return err
		}
		result, err := service.SetBankStatementLineExcluded(e.Request.Context(), tenant.Principal, tenant.Company.Id, id, body.Excluded)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusOK, result)
	})
}
