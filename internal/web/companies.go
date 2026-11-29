package web

import (
	"database/sql"
	"errors"
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/companies"
	"github.com/compdani/lineledger/internal/editlock"
)

const (
	companyCollectionPath = APIPrefix + "/companies"
	companySetupPath      = APIPrefix + "/company-setup"
	companySettingsPath   = APIPrefix + "/companies/{slug}/settings"
)

// RegisterCompanyRoutes mounts US company creation, the setup picker data, and
// the owner company settings screen.
//
//	GET  /api/lineledger/company-setup   staff onboarding (no company required)
//	POST /api/lineledger/companies       staff onboarding; creator becomes owner
//	GET  /api/lineledger/companies/{slug}/settings
//	PUT  /api/lineledger/companies/{slug}/settings
func RegisterCompanyRoutes(r *router.Router[*core.RequestEvent], policy *access.Access, service *companies.Service) {
	registerCompanyMemberRoutes(r, policy, service)
	registerCompanyBrandingRoutes(r, policy, service)

	r.GET(companySetupPath, func(e *core.RequestEvent) error {
		e.Response.Header().Set("Cache-Control", "no-store")
		actor, err := policy.AuthenticateRequest(e.App, e)
		if err != nil {
			return access.ToAPIError(e, err)
		}
		if _, err := policy.AuthorizeStaffOnboarding(e.App, actor); err != nil {
			return access.ToAPIError(e, err)
		}
		options := companies.Options()
		options.Sections = map[string]bool{}
		for _, section := range []auth.Section{auth.SectionEmployees, auth.SectionInventory, auth.SectionFundraising} {
			enabled, err := access.SectionEnabled(e.App, nil, section)
			if err != nil {
				return e.InternalServerError("Couldn't load the setup options.", err)
			}
			options.Sections[string(section)] = enabled
		}
		return e.JSON(http.StatusOK, options)
	})

	r.POST(companyCollectionPath, func(e *core.RequestEvent) error {
		e.Response.Header().Set("Cache-Control", "no-store")
		actor, err := policy.AuthenticateRequest(e.App, e)
		if err != nil {
			return access.ToAPIError(e, err)
		}
		var input companies.CreateInput
		if err := decodeStrictJSON(e, &input); err != nil {
			return err
		}
		created, err := service.Create(e.Request.Context(), actor, input)
		if err != nil {
			return companyError(e, err)
		}
		return e.JSON(http.StatusCreated, created)
	})

	r.GET(companySettingsPath, func(e *core.RequestEvent) error {
		e.Response.Header().Set("Cache-Control", "no-store")
		actor, err := policy.AuthenticateRequest(e.App, e)
		if err != nil {
			return access.ToAPIError(e, err)
		}
		settings, err := service.GetSettings(e.Request.Context(), actor, e.Request.PathValue("slug"))
		if err != nil {
			return companyError(e, err)
		}
		return e.JSON(http.StatusOK, settings)
	})

	r.PUT(companySettingsPath, func(e *core.RequestEvent) error {
		e.Response.Header().Set("Cache-Control", "no-store")
		actor, err := policy.AuthenticateRequest(e.App, e)
		if err != nil {
			return access.ToAPIError(e, err)
		}
		var input companies.UpdateInput
		if err := decodeStrictJSON(e, &input); err != nil {
			return err
		}
		lease := func(txApp core.App, tenant *access.AuthorizedTenant, company *core.Record) (func(core.App) error, error) {
			return beginStaffActionLease(e, txApp, tenant, editlock.ResourceCompanies, company.Id)
		}
		settings, err := service.UpdateSettings(e.Request.Context(), actor, e.Request.PathValue("slug"), input, lease)
		if err != nil {
			var locked *editlock.Locked
			var lost *editlock.Lost
			if errors.As(err, &locked) || errors.As(err, &lost) || errors.Is(err, sql.ErrNoRows) {
				return staffActionLeaseError(e, err)
			}
			return companyError(e, err)
		}
		return e.JSON(http.StatusOK, settings)
	})
}

func companyError(e *core.RequestEvent, err error) error {
	var validation *companies.ValidationError
	switch {
	case errors.As(err, &validation):
		return e.JSON(http.StatusUnprocessableEntity, map[string]any{
			"message": "The given data was invalid.",
			"errors":  validation.Fields,
		})
	case errors.Is(err, companies.ErrCompanyChanged):
		return e.Error(http.StatusConflict, "The company changed since you opened it. Reload before saving.", nil)
	default:
		return access.ToAPIError(e, err)
	}
}
