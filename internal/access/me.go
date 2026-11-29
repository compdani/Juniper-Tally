package access

import (
	"net/http"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// MePath is the authenticated session bootstrap endpoint returning the caller's
// verified identity, audience, and live allowed companies.
const MePath = "/api/lineledger/me"

// MeCompany is one live allowed company entry returned by GET /api/lineledger/me.
// For staff, Role is the member's live company role (owner, admin, accountant, custom).
// For customer and employee portals, Role matches the portal audience (customer or employee).
type MeCompany struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
	Role string `json:"role"`
}

// MeResponse is the exact response envelope for GET /api/lineledger/me.
type MeResponse struct {
	ID               string          `json:"id"`
	Email            string          `json:"email"`
	Name             string          `json:"name"`
	Locale           string          `json:"locale"`
	Audience         string          `json:"audience"`
	Companies        []MeCompany     `json:"companies"`
	CurrentCompany   string          `json:"current_company,omitempty"`
	SiteAdmin        bool            `json:"site_admin,omitempty"`
	OutstandingLegal []legalDocument `json:"outstandingLegal,omitempty"`
}

// handleMe serves GET /api/lineledger/me using PocketBase's native request auth.
//
// Policy notes (see internal/access/README.md for the full matrix):
//   - Fails closed on unauthenticated/expired/rotated tokens (401), PocketBase
//     _superusers or unsupported collections (403), disabled/unverified staff
//     (403), and inactive/unverified/unlinked portal accounts (403).
//   - Intentionally NOT blocked by pending staff legal acceptance, incomplete
//     company setup, or zero company memberships so the app shell can bootstrap
//     session identity and route staff to legal acceptance, company creation, or
//     the setup wizard. Those restrictions apply on tenant business endpoints
//     (AuthorizeCompany / AuthorizeSection / AuthorizeCombinedReport) and native
//     projections (company_nav_summaries, user_preferences).
//   - Customer and employee portal audiences are never gated by staff legal
//     acceptance or company setup completion, and receive only active,
//     non-deleted companies with an active portal_contact_links row for that
//     specific audience (reconciliation and revoked links are excluded).
func (a *Access) handleMe(e *core.RequestEvent) error {
	e.Response.Header().Set("Cache-Control", "no-store")

	principal, err := a.AuthenticateRequest(e.App, e)
	if err != nil {
		return ToAPIError(e, err)
	}
	if !principal.Kind.IsInteractive() {
		return e.ForbiddenError("Actor audience is not permitted.", nil)
	}

	companies, err := a.AllowedCompanies(e.App, principal)
	if err != nil {
		return ToAPIError(e, err)
	}
	if companies == nil {
		companies = []MeCompany{}
	}

	var outstanding []legalDocument
	currentCompany := ""
	if principal.IsStaff() {
		pending, err := OutstandingLegalDocuments(e.App, principal.ActorID, a.opts.RequiredLegalDocs)
		if err != nil {
			return ToAPIError(e, err)
		}
		outstanding, err = legalDocuments(pending)
		if err != nil {
			return ToAPIError(e, err)
		}
		var row struct {
			Slug string `db:"slug"`
		}
		err = e.App.DB().NewQuery(`
			SELECT c.slug
			FROM users u
			INNER JOIN company_members m ON m.company = u.current_company
			INNER JOIN companies c ON c.id = m.company
			WHERE u.id = {:user}
			  AND m.user = u.id
			  AND m.active = 1
			  AND m.revoked_at = ''
			  AND c.active = 1
			  AND c.deleted_at = ''
		`).Bind(dbx.Params{"user": principal.ActorID}).One(&row)
		if err == nil {
			currentCompany = row.Slug
		}
	}

	return e.JSON(http.StatusOK, MeResponse{
		ID:               principal.ActorID,
		Email:            principal.Email,
		Name:             principal.Name,
		Locale:           "en",
		Audience:         string(principal.Kind),
		Companies:        companies,
		CurrentCompany:   currentCompany,
		SiteAdmin:        principal.IsSiteAdmin(),
		OutstandingLegal: outstanding,
	})
}
