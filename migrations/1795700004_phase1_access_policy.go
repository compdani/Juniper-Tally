package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

// Access-policy declarative rule constants mirrored in internal/access/manifest.go.
// Every native exposure in Phase 1 gates on active, verified, non-disabled staff,
// current required legal acceptances, maintenance mode (bypassed only by site_admin),
// and live active company membership + completed company setup where tenant-scoped.
const (
	accessLegalTermsVersion   = "2026-07-28"
	accessLegalPrivacyVersion = "2026-07-28"

	accessStaffEligibleRule = "@request.auth.id != '' && " +
		"@request.auth.collectionName = 'users' && " +
		"@request.auth.verified = true && " +
		"@request.auth.active = true && " +
		"@request.auth.disabled_at = ''"

	accessStaffLegalRule = "@collection.legal_acceptances:terms.user ?= @request.auth.id && " +
		"@collection.legal_acceptances:terms.document_key ?= 'terms' && " +
		"@collection.legal_acceptances:terms.version ?= '" + accessLegalTermsVersion + "' && " +
		"@collection.legal_acceptances:privacy.user ?= @request.auth.id && " +
		"@collection.legal_acceptances:privacy.document_key ?= 'privacy' && " +
		"@collection.legal_acceptances:privacy.version ?= '" + accessLegalPrivacyVersion + "'"

	accessStaffMaintenanceRule = "(@request.auth.site_admin = true || " +
		"(@collection.site_settings:maint.key ?= 'maintenance_mode' && " +
		"@collection.site_settings:maint.enabled ?= false))"

	accessActiveMemberForIDRule = "@collection.company_members.company ?= id && " +
		"@collection.company_members.user ?= @request.auth.id && " +
		"@collection.company_members.active ?= true && " +
		"@collection.company_members.revoked_at ?= ''"

	accessPrefCompanyScopeRule = "(company = '' || (" +
		"company.active = true && " +
		"company.deleted_at = '' && " +
		"company.setup_completed_at != '' && " +
		"@collection.company_members.company ?= company && " +
		"@collection.company_members.user ?= @request.auth.id && " +
		"@collection.company_members.active ?= true && " +
		"@collection.company_members.revoked_at ?= ''" +
		"))"

	// CompanyNavSummariesCollection is the read-only restricted view projection
	// of active, setup-completed companies for authenticated staff navigation.
	CompanyNavSummariesCollection = "company_nav_summaries"

	companyNavSummariesViewQuery = `SELECT
	c.id,
	c.slug,
	c.name,
	c.locale,
	c.currency_code,
	c.organization_type,
	c.setup_completed_at
FROM companies c
WHERE c.active = 1
  AND c.deleted_at = ''
  AND c.setup_completed_at != ''`

	companyNavSummariesReadRule = accessStaffEligibleRule + " && " +
		accessStaffLegalRule + " && " +
		accessStaffMaintenanceRule + " && " +
		accessActiveMemberForIDRule

	userPreferencesReadDeleteRule = "user = @request.auth.id && " +
		accessStaffEligibleRule + " && " +
		accessStaffLegalRule + " && " +
		accessStaffMaintenanceRule + " && " +
		accessPrefCompanyScopeRule

	userPreferencesCreateRule = accessStaffEligibleRule + " && " +
		accessStaffLegalRule + " && " +
		accessStaffMaintenanceRule + " && " +
		accessPrefCompanyScopeRule + " && " +
		"@request.body.id:isset = false && " +
		"@request.body.user:isset = false && " +
		"@request.body.created:isset = false && " +
		"@request.body.updated:isset = false"

	userPreferencesUpdateRule = "user = @request.auth.id && " +
		accessStaffEligibleRule + " && " +
		accessStaffLegalRule + " && " +
		accessStaffMaintenanceRule + " && " +
		accessPrefCompanyScopeRule + " && " +
		"@request.body.id:isset = false && " +
		"@request.body.user:isset = false && " +
		"@request.body.company:isset = false && " +
		"@request.body.pref_key:isset = false && " +
		"@request.body.created:isset = false && " +
		"@request.body.updated:isset = false"
)

func init() {
	m.Register(func(txApp core.App) error {
		if err := applyUserPreferencesAccessRules(txApp); err != nil {
			return fmt.Errorf("apply user_preferences access rules: %w", err)
		}

		if err := createCompanyNavSummariesView(txApp); err != nil {
			return fmt.Errorf("create company_nav_summaries view: %w", err)
		}

		// Ensure native batch API remains disabled for this release (plan item 13).
		settings := txApp.Settings()
		if settings.Batch.Enabled {
			settings.Batch.Enabled = false
			if err := txApp.Save(settings); err != nil {
				return fmt.Errorf("keep native batch API disabled: %w", err)
			}
		}

		return nil
	}, func(txApp core.App) error {
		if col, err := txApp.FindCollectionByNameOrId(CompanyNavSummariesCollection); err == nil && col != nil {
			if err := txApp.Delete(col); err != nil {
				return fmt.Errorf("delete %s view: %w", CompanyNavSummariesCollection, err)
			}
		}

		if prefs, err := txApp.FindCollectionByNameOrId("user_preferences"); err == nil && prefs != nil {
			prefs.ListRule = nil
			prefs.ViewRule = nil
			prefs.CreateRule = nil
			prefs.UpdateRule = nil
			prefs.DeleteRule = nil
			if err := txApp.Save(prefs); err != nil {
				return fmt.Errorf("relock user_preferences rules: %w", err)
			}
		}

		return nil
	})
}

func applyUserPreferencesAccessRules(txApp core.App) error {
	prefs, err := txApp.FindCollectionByNameOrId("user_preferences")
	if err != nil {
		return err
	}

	prefs.ListRule = types.Pointer(userPreferencesReadDeleteRule)
	prefs.ViewRule = types.Pointer(userPreferencesReadDeleteRule)
	prefs.CreateRule = types.Pointer(userPreferencesCreateRule)
	prefs.UpdateRule = types.Pointer(userPreferencesUpdateRule)
	prefs.DeleteRule = types.Pointer(userPreferencesReadDeleteRule)

	return txApp.Save(prefs)
}

func createCompanyNavSummariesView(txApp core.App) error {
	col := core.NewViewCollection(CompanyNavSummariesCollection)
	col.ViewQuery = companyNavSummariesViewQuery
	col.ListRule = types.Pointer(companyNavSummariesReadRule)
	col.ViewRule = types.Pointer(companyNavSummariesReadRule)
	// View collections are strictly read-only; write rules remain nil.
	col.CreateRule = nil
	col.UpdateRule = nil
	col.DeleteRule = nil

	return txApp.Save(col)
}
