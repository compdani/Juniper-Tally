package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(txApp core.App) error {
		users, err := txApp.FindCollectionByNameOrId("users")
		if err != nil {
			return fmt.Errorf("find users collection: %w", err)
		}
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return fmt.Errorf("find companies collection: %w", err)
		}
		customerPortal, err := txApp.FindCollectionByNameOrId("customer_portal_accounts")
		if err != nil {
			return fmt.Errorf("find customer_portal_accounts collection: %w", err)
		}
		employeePortal, err := txApp.FindCollectionByNameOrId("employee_portal_accounts")
		if err != nil {
			return fmt.Errorf("find employee_portal_accounts collection: %w", err)
		}

		if err := createChallengeReservationsCollection(txApp); err != nil {
			return fmt.Errorf("create ll_auth_challenge_reservations collection: %w", err)
		}
		if err := createPortalContactLinksCollection(txApp, companies, users, customerPortal, employeePortal); err != nil {
			return fmt.Errorf("create portal_contact_links collection: %w", err)
		}
		if err := createCompanyInvitationsCollection(txApp, companies, users); err != nil {
			return fmt.Errorf("create company_invitations collection: %w", err)
		}
		if err := createLegalAcceptancesCollection(txApp, users); err != nil {
			return fmt.Errorf("create legal_acceptances collection: %w", err)
		}
		if err := createSecurityEventsCollection(txApp, companies, users); err != nil {
			return fmt.Errorf("create security_events collection: %w", err)
		}
		if err := createAuditRowsCollection(txApp, companies); err != nil {
			return fmt.Errorf("create ll_audit_rows collection: %w", err)
		}

		return nil
	}, func(txApp core.App) error {
		collections := []string{
			"ll_audit_rows",
			"security_events",
			"legal_acceptances",
			"company_invitations",
			"portal_contact_links",
			"ll_auth_challenge_reservations",
		}
		for _, name := range collections {
			if col, err := txApp.FindCollectionByNameOrId(name); err == nil && col != nil {
				if err := txApp.Delete(col); err != nil {
					return fmt.Errorf("delete %s collection: %w", name, err)
				}
			}
		}

		return nil
	})
}

func createChallengeReservationsCollection(txApp core.App) error {
	col := core.NewBaseCollection("ll_auth_challenge_reservations")
	// Strictly locked (nil): internal atomic single-use OTP/MFA reservation table.
	col.Fields.Add(
		&core.TextField{
			Name:     "collection_name",
			Required: true,
			Max:      64,
		},
		&core.TextField{
			Name:     "record_id",
			Required: true,
			Max:      64,
		},
		&core.TextField{
			Name:     "otp_id",
			Required: true,
			Max:      64,
		},
		&core.TextField{
			Name:     "mfa_id",
			Required: false,
			Max:      64,
		},
		&core.DateField{
			Name:     "expires_at",
			Required: true,
		},
		&core.AutodateField{
			Name:     "created",
			OnCreate: true,
		},
		&core.AutodateField{
			Name:     "updated",
			OnCreate: true,
			OnUpdate: true,
		},
	)

	// Separate unique keys on otp_id and non-empty mfa_id guarantee at most one
	// successful completion per underlying OTP or staff password-first MFA challenge.
	col.AddIndex("idx_ll_auth_res_otp_id", true, "`otp_id`", "")
	col.AddIndex("idx_ll_auth_res_mfa_id", true, "`mfa_id`", "`mfa_id` != ''")
	col.AddIndex("idx_ll_auth_res_expires_at", false, "`expires_at`", "")

	return txApp.Save(col)
}

func createPortalContactLinksCollection(
	txApp core.App,
	companies, users, customerPortal, employeePortal *core.Collection,
) error {
	col := core.NewBaseCollection("portal_contact_links")
	// Strictly locked (nil): server-controlled portal enrollment and reconciliation state.
	col.Fields.Add(
		&core.SelectField{
			Name:      "audience",
			Values:    []string{"customer", "employee"},
			Required:  true,
			MaxSelect: 1,
		},
		&core.RelationField{
			Name:         "company",
			CollectionId: companies.Id,
			Required:     true,
			MaxSelect:    1,
		},
		&core.RelationField{
			Name:         "customer_account",
			CollectionId: customerPortal.Id,
			Required:     false,
			MaxSelect:    1,
		},
		&core.RelationField{
			Name:         "employee_account",
			CollectionId: employeePortal.Id,
			Required:     false,
			MaxSelect:    1,
		},
		&core.TextField{
			Name:     "account_id",
			Required: true,
			Max:      64,
		},
		&core.TextField{
			Name:     "normalized_email",
			Required: true,
			Max:      255,
		},
		&core.TextField{
			Name:     "contact_ref",
			Required: true,
			Max:      120,
		},
		&core.SelectField{
			Name:      "status",
			Values:    []string{"active", "reconciliation", "revoked"},
			Required:  true,
			MaxSelect: 1,
		},
		&core.TextField{
			Name: "reconciliation_reason",
			Max:  500,
		},
		&core.RelationField{
			Name:         "enrolled_by",
			CollectionId: users.Id,
			Required:     false,
			MaxSelect:    1,
		},
		&core.DateField{
			Name: "enrolled_at",
		},
		&core.RelationField{
			Name:         "revoked_by",
			CollectionId: users.Id,
			Required:     false,
			MaxSelect:    1,
		},
		&core.DateField{
			Name: "revoked_at",
		},
		&core.TextField{
			Name: "revoked_reason",
			Max:  500,
		},
		&core.AutodateField{
			Name:     "created",
			OnCreate: true,
		},
		&core.AutodateField{
			Name:     "updated",
			OnCreate: true,
			OnUpdate: true,
		},
	)

	// Unique active tenant + account per audience, and unique active contact per tenant/audience.
	col.AddIndex("idx_portal_links_current_contact", true, "`audience`, `company`, `contact_ref`", "`status` != 'revoked'")
	col.AddIndex(
		"idx_portal_links_active_tenant_account",
		true,
		"`audience`, `company`, `account_id`",
		"`status` = 'active'",
	)
	col.AddIndex(
		"idx_portal_links_active_contact",
		true,
		"`audience`, `company`, `contact_ref`",
		"`status` = 'active'",
	)
	col.AddIndex("idx_portal_links_account_status", false, "`audience`, `account_id`, `status`", "")
	col.AddIndex("idx_portal_links_company_email", false, "`audience`, `company`, `normalized_email`, `status`", "")

	return txApp.Save(col)
}

func createCompanyInvitationsCollection(txApp core.App, companies, users *core.Collection) error {
	col := core.NewBaseCollection("company_invitations")
	// Strictly locked (nil): invitation tokens are hashed and redeemed transactionally in Go.
	col.Fields.Add(
		&core.RelationField{
			Name:         "company",
			CollectionId: companies.Id,
			Required:     true,
			MaxSelect:    1,
		},
		&core.EmailField{
			Name:     "email",
			Required: true,
		},
		&core.TextField{
			Name:     "normalized_email",
			Required: true,
			Max:      255,
		},
		&core.SelectField{
			Name:      "role",
			Values:    assignableCompanyRoles,
			Required:  true,
			MaxSelect: 1,
		},
		&core.SelectField{
			Name:      "sections",
			Values:    companySections,
			Required:  false,
			MaxSelect: len(companySections),
		},
		&core.TextField{
			Name:     "token_hash",
			Required: true,
			Hidden:   true,
			Max:      128,
		},
		&core.RelationField{
			Name:         "invited_by",
			CollectionId: users.Id,
			Required:     false,
			MaxSelect:    1,
		},
		&core.DateField{
			Name:     "expires_at",
			Required: true,
		},
		&core.DateField{
			Name: "accepted_at",
		},
		&core.RelationField{
			Name:         "accepted_by",
			CollectionId: users.Id,
			Required:     false,
			MaxSelect:    1,
		},
		&core.DateField{
			Name: "cancelled_at",
		},
		&core.AutodateField{
			Name:     "created",
			OnCreate: true,
		},
		&core.AutodateField{
			Name:     "updated",
			OnCreate: true,
			OnUpdate: true,
		},
	)

	col.AddIndex("idx_company_invitations_token_hash", true, "`token_hash`", "")
	col.AddIndex(
		"idx_company_invitations_pending_unique",
		true,
		"`company`, `normalized_email`",
		"`accepted_at` = '' AND `cancelled_at` = ''",
	)
	col.AddIndex("idx_company_invitations_company_email", false, "`company`, `normalized_email`", "")

	return txApp.Save(col)
}

func createLegalAcceptancesCollection(txApp core.App, users *core.Collection) error {
	col := core.NewBaseCollection("legal_acceptances")
	// Strictly locked (nil): immutable legal acceptance history.
	col.Fields.Add(
		&core.RelationField{
			Name:         "user",
			CollectionId: users.Id,
			Required:     true,
			MaxSelect:    1,
		},
		&core.SelectField{
			Name:      "document_key",
			Values:    []string{"terms", "privacy"},
			Required:  true,
			MaxSelect: 1,
		},
		&core.TextField{
			Name:     "version",
			Required: true,
			Max:      64,
		},
		&core.DateField{
			Name:     "accepted_at",
			Required: true,
		},
		&core.TextField{
			Name: "ip_address",
			Max:  64,
		},
		&core.TextField{
			Name: "user_agent",
			Max:  512,
		},
		&core.AutodateField{
			Name:     "created",
			OnCreate: true,
		},
	)

	col.AddIndex("idx_legal_acceptances_user_doc", true, "`user`, `document_key`, `version`", "")

	return txApp.Save(col)
}

func createSecurityEventsCollection(txApp core.App, companies, users *core.Collection) error {
	col := core.NewBaseCollection("security_events")
	// Strictly locked (nil): append-only security event log.
	col.Fields.Add(
		&core.DateField{
			Name:     "recorded_at",
			Required: true,
		},
		&core.TextField{
			Name:     "event",
			Required: true,
			Max:      80,
		},
		&core.TextField{
			Name: "actor_collection",
			Max:  64,
		},
		&core.TextField{
			Name: "actor_id",
			Max:  64,
		},
		&core.RelationField{
			Name:         "user",
			CollectionId: users.Id,
			Required:     false,
			MaxSelect:    1,
		},
		&core.RelationField{
			Name:         "company",
			CollectionId: companies.Id,
			Required:     false,
			MaxSelect:    1,
		},
		&core.TextField{
			Name: "attempted_email",
			Max:  255,
		},
		&core.TextField{
			Name: "ip_address",
			Max:  64,
		},
		&core.TextField{
			Name: "user_agent",
			Max:  512,
		},
		&core.JSONField{
			Name:    "metadata",
			MaxSize: 65536,
		},
		&core.AutodateField{
			Name:     "created",
			OnCreate: true,
		},
	)

	col.AddIndex("idx_security_events_recorded_at", false, "`recorded_at`", "")
	col.AddIndex("idx_security_events_user_event", false, "`user`, `event`, `recorded_at`", "")
	col.AddIndex("idx_security_events_company_event", false, "`company`, `event`, `recorded_at`", "")

	return txApp.Save(col)
}

func createAuditRowsCollection(txApp core.App, companies *core.Collection) error {
	col := core.NewBaseCollection("ll_audit_rows")
	// Strictly locked (nil): append-only internal audit rows.
	col.Fields.Add(
		&core.DateField{
			Name:     "occurred_at",
			Required: true,
		},
		&core.RelationField{
			Name:         "company",
			CollectionId: companies.Id,
			Required:     false,
			MaxSelect:    1,
		},
		&core.TextField{
			Name: "actor_collection",
			Max:  64,
		},
		&core.TextField{
			Name: "actor_id",
			Max:  64,
		},
		&core.TextField{
			Name:     "action",
			Required: true,
			Max:      100,
		},
		&core.TextField{
			Name: "resource_type",
			Max:  80,
		},
		&core.TextField{
			Name: "resource_id",
			Max:  64,
		},
		&core.JSONField{
			Name:    "payload",
			MaxSize: 131072,
		},
		&core.AutodateField{
			Name:     "created",
			OnCreate: true,
		},
	)

	col.AddIndex("idx_ll_audit_rows_company_occurred", false, "`company`, `occurred_at`", "")
	col.AddIndex("idx_ll_audit_rows_resource", false, "`resource_type`, `resource_id`", "")

	return txApp.Save(col)
}
