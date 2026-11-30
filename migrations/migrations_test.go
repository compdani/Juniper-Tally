package migrations_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	_ "ganigeorgiev.com/pocketbase/pocketbase/migrations"

	"github.com/compdani/lineledger/internal/audit"
	_ "github.com/compdani/lineledger/migrations"
)

func newFreshApp(t *testing.T) *core.BaseApp {
	t.Helper()

	app := core.NewBaseApp(core.BaseAppConfig{
		DataDir: t.TempDir(),
	})
	if err := app.Bootstrap(); err != nil {
		t.Fatalf("bootstrap fresh app: %v", err)
	}
	app.Settings().Logs.MaxDays = 0
	t.Cleanup(func() {
		_ = app.ClearBootstrap()
	})
	return app
}

func TestPhase1MigrationsFreshInstallIdempotentAndReversible(t *testing.T) {
	app := newFreshApp(t)
	original, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	batchEnabled := app.Settings().Batch.Enabled

	runner := core.NewMigrationsRunner(app, core.AppMigrations)
	applied, err := runner.Up()
	if err != nil {
		t.Fatalf("apply app migrations on fresh DB: %v", err)
	}

	wantOrder := []string{
		"1795700001_phase1_identity_collections.go",
		"1795700002_phase1_company_and_policy_collections.go",
		"1795700003_phase1_internal_identity_records.go",
		"1795700004_phase1_access_policy.go",
		"1795700005_phase2_posting.go",
		"1795700006_phase2_audit.go",
		"1795700007_phase5_quickbooks_wizard.go",
		"1795700008_phase5_subledgers.go",
		"1795700009_phase5_jobs.go",
		"1795700010_phase3_inventory_layers.go",
		"1795700011_phase3_tax_payroll.go",
		"1795700012_phase4_api_keys.go",
		"1795700013_phase4_schedules.go",
		"1795700014_juniper_tally_legal.go",
		"1795700015_phase4_edit_locks.go",
		"1795700016_phase4_asset_categories.go",
		"1795700017_phase4_asset_category_edit_locks.go",
		"1795700018_phase4_exchange_rates.go",
		"1795700019_phase4_payment_terms.go",
		"1795700020_phase4_tax_code_fields.go",
		"1795700021_phase4_payment_methods.go",
		"1795700022_phase4_journal_line_tax_code.go",
		"1795700023_phase4_bank_reconciliations.go",
		"1795700024_phase4_account_default_tax_code.go",
		"1795700025_phase4_master_data_edit_locks.go",
		"1795700026_phase4_contact_defaults.go",
		"1795700027_phase4_item_defaults.go",
		"1795700028_phase4_contact_edit_locks.go",
		"1795700029_phase4_v1_banking_fields.go",
		"1795700030_phase4_bank_statement_imports.go",
		"1795700031_phase4_banking_item_edit_locks.go",
		"1795700032_phase4_assets.go",
		"1795700033_phase4_asset_edit_locks.go",
		"1795700034_phase4_bank_rules.go",
		"1795700035_phase4_expenses.go",
		"1795700036_phase4_bill_multicurrency.go",
		"1795700037_phase4_expense_edit_locks.go",
		"1795700038_phase4_bill_payment_multicurrency.go",
		"1795700100_durable_work.go",
		"1795700101_depreciation_drafts.go",
		"1795700102_time_off_accrual.go",
		"1795700103_recurring_schedules.go",
		"1795700104_reminder_tiers.go",
		"1795700105_recurring_occurrences.go",
		"1795700106_receivables_currency.go",
		"1795700107_payment_funding_currency.go",
		"1795700108_currency_revaluations.go",
		"1795700109_bill_line_taxes.go",
		"1795700110_tax_return_lifecycle.go",
		"1795700111_tax_return_payments.go",
		"1795700112_staff_action_resources.go",
		"1795700113_stock_adjustment_line_notes.go",
		"1795700114_item_components.go",
		"1795700115_payroll_ytd.go",
		"1795700119_payroll_cheques.go",
		"1795700120_payroll_policy_accruals.go",
		"1795700121_payroll_run_earnings.go",
		"1795700122_payroll_recurring_items.go",
		"1795700123_payroll_accrual_settlements.go",
		"1795700124_report_budgets.go",
		"1795700125_vendor_1099_tracking.go",
		"1795700126_saved_reports.go",
		"1795700127_report_email_schedules.go",
		"1795700128_stock_movement_reversal_links.go",
		"1795700129_sales_receipts.go",
		"1795700130_document_reconciliation.go",
		"1795700200_phase4_invoice_customer_po.go",
		"1795700201_phase4_invoice_edit_locks.go",
		"1795700202_phase4_credit_memo_edit_locks.go",
		"1795700203_phase4_sales_purchase_transfers.go",
		"1795700204_phase4_document_repost_refunds.go",
		"1795700205_phase4_credit_memo_line_tax.go",
		"1795700206_phase4_recurring_edit_locks.go",
		"1795700207_phase4_draft_soft_deletes.go",
		"1795700208_company_settings.go",
		"1795700209_purchase_orders_vendor_credits.go",
		"1795700210_reporting_dimensions.go",
		"1795700211_document_line_discounts.go",
		"1795700212_company_branding.go",
		"1795700300_phase4_journal_entry_templates.go",
		"1795700301_phase4_estimates.go",
		"1795700302_late_reporting_dimension_lines.go",
		"1795700303_bank_statement_original_files.go",
		"1795700304_create_attachments.go",
		"1795700400_mcp_write_proposals.go",
		"1795700401_mcp_oauth.go",
		"1795700500_budget_scope_and_edit_locks.go",
		"1795700600_form_styles.go",
		"1795700601_invoice_templates.go",
		"1795700602_invoice_shipping_fields.go",
		"1795700650_fundraising_membership.go",
		"1795700700_stripe_connect.go",
		"1795700749_company_contact_details.go",
		"1795700750_company_module_features.go",
		"1795700840_personal_settings_company_profile.go",
		"1795700850_payroll_schedules_time_entries.go",
		"1795700851_time_off_requests.go",
		"1795700900_opening_balances.go",
		"1795700950_payroll_profile_settings.go",
		"1795701000_tenant_backups.go",
		"1795701100_document_folders.go",
		"1795701101_inbox_items.go",
		"1795701102_inbound_email.go",
		"1795701200_admin_support.go",
		"1795701250_employee_portal_password.go",
		"1795701400_daily_insights.go",
		"1795701401_recurring_soft_deletes.go",
		"1795701450_staff_sessions.go",
		"1795701451_invoice_line_service_date.go",
		"1795701452_payroll_module_switch.go",
		"1795701453_inventory_default_accounts.go",
		"1795701454_other_names.go",
		"1795701455_contact_profile_fields.go",
		"1795701550_phase4_review_tax_payment_locks.go",
		"1795701551_cheque_line_tax_overrides.go",
		"1795701553_company_cheque_calibration.go",
		"1795701600_period_lock_mode.go",
		"1795701601_item_category_hierarchy.go",
		"1795701750_new_device_login_link.go",
		"1795701850_bill_line_tax_overrides.go",
		"1795701851_invoice_document_discount.go",
		"1795701852_credit_memo_customer_message.go",
		"1795701853_sales_order_shipping_fields.go",
		"1795701854_company_warn_duplicate_bill_no.go",
		"1795701950_invoice_payment_requests.go",
		"1795701951_company_automation_settings.go",
		"1795701952_invoice_void_tracking.go",
		"1795701953_document_void_tracking.go",
		"1795701954_journal_template_tax_code.go",
		"1795701955_memorized_report_order.go",
		"1795701956_payroll_profile_generic_fields.go",
		"1795701958_payroll_tax_payment_attribution.go",
		"1795701959_staff_two_factor_enrollment.go",
		"1795702050_payroll_profile_amounts.go",
		"1795702100_audit_request_details.go",
		"1795702101_prune_report_section_accounts.go",
		"1795702102_asset_source.go",
		"1795702103_stock_movement_details.go",
		"1795702150_payroll_wage_snapshot.go",
		"1795702200_journal_audit_indexes.go",
		"1795702201_combined_balance_sheet_sections.go",
		"1795702250_inventory_types_and_reasons.go",
		"1795702500_staff_auth_limits.go",
		"1795702501_backup_export_requester_optional.go",
		"1795702502_quickbooks_upload_limit.go",
	}
	if !slices.Equal(applied, wantOrder) {
		t.Fatalf("applied migrations = %v, want %v", applied, wantOrder)
	}
	for _, check := range []struct {
		collection, field string
		want              []string
	}{
		{"items", "type", []string{"inventory", "non_inventory", "service", "other_charge", "bundle"}},
		{"stock_adjustments", "reason", []string{"opening_balance", "shrinkage", "damage", "recount", "write_off", "other"}},
	} {
		collection, err := app.FindCollectionByNameOrId(check.collection)
		if err != nil {
			t.Fatalf("find %s: %v", check.collection, err)
		}
		selectField, ok := collection.Fields.GetByName(check.field).(*core.SelectField)
		if !ok || !slices.Equal(selectField.Values, check.want) {
			t.Fatalf("%s.%s values = %v, want %v", check.collection, check.field, selectField.Values, check.want)
		}
	}

	// Re-running migrations must be a clean no-op.
	reapplied, err := runner.Up()
	if err != nil {
		t.Fatalf("re-run app migrations: %v", err)
	}
	if len(reapplied) != 0 {
		t.Fatalf("expected 0 re-applied migrations, got %v", reapplied)
	}

	if err := app.ReloadCachedCollections(); err != nil {
		t.Fatalf("reload cached collections: %v", err)
	}

	for _, check := range []struct {
		collection string
		fields     []string
	}{
		{"form_styles", []string{"public_id", "company", "name", "layout", "show_logo", "accent_color", "footer_message", "is_default", "is_active"}},
		{"invoice_templates", []string{"public_id", "company", "name", "is_active", "deleted_at"}},
		{"invoice_template_lines", []string{"public_id", "company", "invoice_template", "account", "description", "quantity", "unit_price_cents", "tax_code", "class", "location", "line_order"}},
		{"sales_orders", []string{"customer_po", "ship_date", "ship_via", "fob", "tracking_no"}},
		{"memorized_reports", []string{"sort_order"}},
		{"journal_entry_template_lines", []string{"tax_code"}},
		{"invoices", []string{"form_style", "customer_message", "ship_date", "ship_via", "fob", "tracking_no", "document_discount_cents", "document_discount_pct", "voided_at", "voided_by_user"}},
		{"invoice_payment_requests", []string{"public_id", "company", "invoice", "label", "request_type", "percent", "amount_cents", "due_date", "status", "sort_order", "deleted_at"}},
		{"employee_time_off_policies", []string{"effective_date"}},
		{"employee_payroll_profiles", []string{"class", "location", "payroll_schedule", "wage_expense_account", "termination_date"}},
		{"credit_memos", []string{"customer_message"}},
		{"companies", []string{"auto_apply_customer_credits", "warn_duplicate_bill_no", "require_two_factor"}},
		{"bill_lines", []string{"has_tax_override", "tax_override_cents", "has_secondary_tax_override", "secondary_tax_override_cents"}},
		{"companies", []string{"payroll_overtime_weekly_threshold_hours", "portal_team_calendar", "payroll_contact_name", "payroll_contact_email", "payroll_contact_phone", "payroll_work_location"}},
		{"employee_payroll_profiles", []string{"approver"}},
	} {
		collection, err := app.FindCollectionByNameOrId(check.collection)
		if err != nil {
			t.Fatalf("find %s collection: %v", check.collection, err)
		}
		for _, field := range check.fields {
			if collection.Fields.GetByName(field) == nil {
				t.Fatalf("%s is missing field %q", check.collection, field)
			}
		}
	}
	locks, err := app.FindCollectionByNameOrId("edit_locks")
	if err != nil {
		t.Fatal(err)
	}
	resourceField, ok := locks.Fields.GetByName("resource").(*core.SelectField)
	if !ok || resourceField == nil {
		t.Fatal("edit_locks.resource is not a select field")
	}
	for _, resource := range []string{"form_styles", "invoice_templates"} {
		if !slices.Contains(resourceField.Values, resource) {
			t.Fatalf("edit_locks.resource is missing %q", resource)
		}
	}

	// Verify native batch API is disabled.
	if app.Settings().Batch.Enabled {
		t.Fatal("expected native batch API to be disabled")
	}

	// Verify users (staff) auth collection configuration.
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatalf("find users collection: %v", err)
	}
	if !users.IsAuth() {
		t.Fatal("users collection must be an auth collection")
	}
	if users.UpdateRule != nil || users.DeleteRule != nil || users.ManageRule != nil {
		t.Fatalf("users update/delete/manage rules must stay locked: update=%v delete=%v manage=%v",
			users.UpdateRule, users.DeleteRule, users.ManageRule)
	}
	if users.AuthRule == nil || *users.AuthRule != "verified = true && active = true && disabled_at = ''" {
		t.Fatalf("unexpected users AuthRule: %v", users.AuthRule)
	}
	if !users.PasswordAuth.Enabled || !users.OTP.Enabled || !users.MFA.Enabled || users.OAuth2.Enabled {
		t.Fatalf("unexpected users auth methods: password=%v otp=%v mfa=%v oauth2=%v",
			users.PasswordAuth.Enabled, users.OTP.Enabled, users.MFA.Enabled, users.OAuth2.Enabled)
	}
	if users.MFA.Rule != "" {
		t.Fatalf("staff MFA must be unconditional, got rule %q", users.MFA.Rule)
	}
	if users.OTP.Duration != 300 || users.MFA.Duration != 300 || users.OTP.Length != 8 {
		t.Fatalf("unexpected staff OTP/MFA windows: otp=%ds/%d mfa=%ds",
			users.OTP.Duration, users.OTP.Length, users.MFA.Duration)
	}
	if users.AuthToken.Duration != 8*3600 {
		t.Fatalf("staff auth token duration = %ds, want %ds", users.AuthToken.Duration, 8*3600)
	}
	if !users.AuthAlert.Enabled {
		t.Fatal("expected staff AuthAlert to be enabled")
	}
	if !strings.Contains(users.VerificationTemplate.Body, "{APP_URL}/auth/confirm-verification#token={TOKEN}") {
		t.Fatalf("unexpected staff verification template: %s", users.VerificationTemplate.Body)
	}
	if !strings.Contains(users.ResetPasswordTemplate.Body, "{APP_URL}/auth/confirm-password-reset#token={TOKEN}") {
		t.Fatalf("unexpected staff password reset template: %s", users.ResetPasswordTemplate.Body)
	}
	if !strings.Contains(users.ConfirmEmailChangeTemplate.Body, "{APP_URL}/auth/confirm-email-change#token={TOKEN}") {
		t.Fatalf("unexpected staff email change template: %s", users.ConfirmEmailChangeTemplate.Body)
	}
	if users.Fields.GetByName("avatar") != nil {
		t.Fatal("staff auth collection unexpectedly exposes avatar uploads")
	}
	assertHasIndexContaining(t, users, "COLLATE NOCASE")

	// Verify both separate OTP-only portal collections.
	for _, portalName := range []string{"customer_portal_accounts", "employee_portal_accounts"} {
		col, err := app.FindCollectionByNameOrId(portalName)
		if err != nil {
			t.Fatalf("find %s collection: %v", portalName, err)
		}
		if !col.IsAuth() {
			t.Fatalf("%s must be an auth collection", portalName)
		}
		if col.PasswordAuth.Enabled || col.OAuth2.Enabled || col.MFA.Enabled || !col.OTP.Enabled {
			t.Fatalf("%s must be OTP-only: password=%v oauth2=%v mfa=%v otp=%v",
				portalName, col.PasswordAuth.Enabled, col.OAuth2.Enabled, col.MFA.Enabled, col.OTP.Enabled)
		}
		if col.AuthToken.Duration != 3600 || col.OTP.Duration != 300 || col.OTP.Length != 8 {
			t.Fatalf("%s unexpected lifetimes: token=%ds otp=%ds/%d",
				portalName, col.AuthToken.Duration, col.OTP.Duration, col.OTP.Length)
		}
		if col.CreateRule != nil || col.UpdateRule != nil || col.DeleteRule != nil || col.ManageRule != nil {
			t.Fatalf("%s write/manage rules must stay locked", portalName)
		}
		assertHasIndexContaining(t, col, "COLLATE NOCASE")
	}

	// Verify every sensitive data, policy, and internal collection keeps ALL API rules locked (nil).
	lockedCollections := []string{
		"site_settings",
		"companies",
		"company_members",
		"ll_auth_challenge_reservations",
		"ll_staff_auth_limits",
		"ll_portal_password_sessions",
		"portal_contact_links",
		"company_invitations",
		"legal_acceptances",
		"daily_insights",
		"security_events",
		"ll_audit_rows",
		"mcp_write_proposals",
		"ll_oauth_clients",
		"ll_oauth_auth_codes",
		"ll_oauth_access_tokens",
		"ll_oauth_refresh_tokens",
		"ll_oauth_pkce",
		"ll_oauth_keys",
		"ll_oauth_consents",
	}
	for _, name := range lockedCollections {
		col, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			t.Fatalf("find locked collection %q: %v", name, err)
		}
		if col.ListRule != nil || col.ViewRule != nil || col.CreateRule != nil || col.UpdateRule != nil || col.DeleteRule != nil {
			t.Fatalf("collection %q must have all API rules locked (nil), got list=%v view=%v create=%v update=%v delete=%v",
				name, col.ListRule, col.ViewRule, col.CreateRule, col.UpdateRule, col.DeleteRule)
		}
	}

	// Verify item 13 native projections: user_preferences self-owned rules and company_nav_summaries read-only view.
	prefsCol, err := app.FindCollectionByNameOrId("user_preferences")
	if err != nil {
		t.Fatalf("find user_preferences collection: %v", err)
	}
	if prefsCol.ListRule == nil || prefsCol.ViewRule == nil || prefsCol.CreateRule == nil || prefsCol.UpdateRule == nil || prefsCol.DeleteRule == nil {
		t.Fatalf("user_preferences must have declarative self-owned rules after migration 0004")
	}
	if !strings.Contains(*prefsCol.CreateRule, "@request.body.user:isset = false") ||
		!strings.Contains(*prefsCol.UpdateRule, "@request.body.company:isset = false") {
		t.Fatalf("user_preferences write rules must lock server-managed user/company keys")
	}

	navView, err := app.FindCollectionByNameOrId("company_nav_summaries")
	if err != nil {
		t.Fatalf("find company_nav_summaries view collection: %v", err)
	}
	if !navView.IsView() {
		t.Fatalf("company_nav_summaries must be a view collection, got type %q", navView.Type)
	}
	if navView.ListRule == nil || navView.ViewRule == nil {
		t.Fatalf("company_nav_summaries must define declarative ListRule and ViewRule")
	}
	if navView.CreateRule != nil || navView.UpdateRule != nil || navView.DeleteRule != nil {
		t.Fatalf("company_nav_summaries write rules must stay locked (nil)")
	}

	assertPhase2PostingSchema(t, app)
	assertPhase2AuditSchema(t, app)

	// Migration 1795700208 adds the Laravel companies.settings JSON document.
	companiesCol, err := app.FindCollectionByNameOrId("companies")
	if err != nil {
		t.Fatal(err)
	}
	settingsField, ok := companiesCol.Fields.GetByName("settings").(*core.JSONField)
	if !ok || settingsField == nil || settingsField.MaxSize != 262144 {
		t.Fatalf("companies.settings must stay a JSON field with the 256 KiB max size (logos live in protected file fields), got %#v", companiesCol.Fields.GetByName("settings"))
	}

	// Migration 1795700212 adds the Laravel branding columns and both protected
	// logo uploads (2 MiB each).
	for _, name := range []string{"brand_name", "brand_initials", "brand_text_color", "brand_background_color"} {
		field, ok := companiesCol.Fields.GetByName(name).(*core.TextField)
		if !ok || field == nil {
			t.Fatalf("companies.%s must be a TextField, got %#v", name, companiesCol.Fields.GetByName(name))
		}
	}
	if _, ok := companiesCol.Fields.GetByName("document_logo_max_height").(*core.NumberField); !ok {
		t.Fatal("companies.document_logo_max_height must be a NumberField")
	}
	for _, name := range []string{"logo", "document_logo"} {
		field, ok := companiesCol.Fields.GetByName(name).(*core.FileField)
		if !ok || field == nil {
			t.Fatalf("companies.%s must be a FileField, got %#v", name, companiesCol.Fields.GetByName(name))
		}
		if !field.Protected || field.MaxSelect != 1 || field.MaxSize != 2*1024*1024 {
			t.Fatalf("companies.%s must be one protected 2 MiB file, got %#v", name, field)
		}
	}

	// Migration 1795700750 adds Laravel's module feature switches.
	for _, name := range []string{
		"features_employees", "features_inventory", "features_fixed_assets",
		"features_estimates", "features_sales_orders", "features_purchase_orders",
		"features_recurring_invoices", "features_recurring_bills", "features_classes",
		"features_locations", "features_budgets",
	} {
		if _, ok := companiesCol.Fields.GetByName(name).(*core.BoolField); !ok {
			t.Fatalf("companies.%s must be a BoolField, got %#v", name, companiesCol.Fields.GetByName(name))
		}
	}

	// Verify company_members roles and sections match Laravel enums.
	membersCol, err := app.FindCollectionByNameOrId("company_members")
	if err != nil {
		t.Fatal(err)
	}
	roleField, ok := membersCol.Fields.GetByName("role").(*core.SelectField)
	if !ok {
		t.Fatal("company_members.role must be a SelectField")
	}
	wantRoles := []string{"owner", "admin", "accountant", "custom"}
	if !slices.Equal(roleField.Values, wantRoles) {
		t.Fatalf("company_members.role values = %v, want %v", roleField.Values, wantRoles)
	}
	sectionsField, ok := membersCol.Fields.GetByName("sections").(*core.SelectField)
	if !ok {
		t.Fatal("company_members.sections must be a SelectField")
	}
	wantSections := []string{
		"customers", "vendors", "employees", "payroll", "inventory",
		"accounting", "banking", "inbox", "fundraising", "reports",
		"lists", "documents", "settings",
	}
	if !slices.Equal(sectionsField.Values, wantSections) || sectionsField.MaxSelect != len(wantSections) {
		t.Fatalf("company_members.sections = %v (maxSelect=%d), want %v",
			sectionsField.Values, sectionsField.MaxSelect, wantSections)
	}
	assertHasIndexContaining(t, membersCol, "idx_company_members_company_user")

	// Verify single-use reservation unique indexes on both otp_id and mfa_id.
	resCol, err := app.FindCollectionByNameOrId("ll_auth_challenge_reservations")
	if err != nil {
		t.Fatal(err)
	}
	assertHasIndexContaining(t, resCol, "idx_ll_auth_res_otp_id")
	assertHasIndexContaining(t, resCol, "idx_ll_auth_res_mfa_id")

	// Migration 1795701250 adds the per-company employee portal password hash
	// (hidden from every API response) and its company-bound session table.
	portalLinks, err := app.FindCollectionByNameOrId("portal_contact_links")
	if err != nil {
		t.Fatal(err)
	}
	passwordField, ok := portalLinks.Fields.GetByName("portal_password_hash").(*core.TextField)
	if !ok || passwordField == nil || !passwordField.Hidden {
		t.Fatalf("portal_contact_links.portal_password_hash must be a hidden TextField, got %#v", portalLinks.Fields.GetByName("portal_password_hash"))
	}
	passwordSessions, err := app.FindCollectionByNameOrId("ll_portal_password_sessions")
	if err != nil {
		t.Fatalf("find ll_portal_password_sessions: %v", err)
	}
	if passwordSessions.ListRule != nil || passwordSessions.ViewRule != nil || passwordSessions.CreateRule != nil ||
		passwordSessions.UpdateRule != nil || passwordSessions.DeleteRule != nil {
		t.Fatal("ll_portal_password_sessions API rules must stay locked")
	}
	sessionField, ok := passwordSessions.Fields.GetByName("session_hash").(*core.TextField)
	if !ok || sessionField == nil || !sessionField.Hidden {
		t.Fatalf("ll_portal_password_sessions.session_hash must be a hidden TextField, got %#v", passwordSessions.Fields.GetByName("session_hash"))
	}
	assertHasIndexContaining(t, passwordSessions, "idx_ll_portal_password_sessions_hash")

	// Verify public registration defaults to closed in site_settings and that
	// users.CreateRule declaratively enforces it (even with another setting enabled).
	regSetting, err := app.FindFirstRecordByFilter("site_settings", "key = 'registrations_enabled'")
	if err != nil {
		t.Fatalf("find seeded registrations_enabled setting: %v", err)
	}
	if regSetting.GetBool("enabled") {
		t.Fatal("registrations_enabled must default to false")
	}
	if users.CreateRule == nil || !strings.Contains(*users.CreateRule, "@collection.site_settings.key ?= 'registrations_enabled'") {
		t.Fatalf("users.CreateRule must declaratively gate on site_settings registrations_enabled, got %v", users.CreateRule)
	}

	// Prove declaratively (without any Go auth hooks registered) that enabling an
	// unrelated site_settings row does NOT open public signup on users.CreateRule.
	maint, err := app.FindFirstRecordByFilter("site_settings", "key = 'maintenance_mode'")
	if err != nil {
		t.Fatalf("find maintenance_mode setting: %v", err)
	}
	maint.Set("enabled", true)
	if err := app.Save(maint); err != nil {
		t.Fatalf("enable maintenance_mode: %v", err)
	}
	router, err := apis.NewRouter(app)
	if err != nil {
		t.Fatalf("build router: %v", err)
	}
	mux, err := router.BuildMux()
	if err != nil {
		t.Fatalf("build mux: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/collections/users/records", bytes.NewReader([]byte(`{
		"name": "Blocked Guest",
		"email": "blocked.guest@example.test",
		"password": "CorrectHorseBattery9!",
		"passwordConfirm": "CorrectHorseBattery9!"
	}`)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("declarative users.CreateRule allowed signup while registrations_enabled=false: status=%d body=%s", rec.Code, rec.Body.String())
	}

	revertedPhase4, err := runner.Down(len(wantOrder) - 11)
	if err != nil {
		t.Fatalf("revert fork legal policy and Phase 4 foundations: %v", err)
	}
	if !slices.Equal(revertedPhase4, []string{
		"1795702502_quickbooks_upload_limit.go",
		"1795702501_backup_export_requester_optional.go",
		"1795702500_staff_auth_limits.go",
		"1795702250_inventory_types_and_reasons.go",
		"1795702201_combined_balance_sheet_sections.go",
		"1795702200_journal_audit_indexes.go",
		"1795702150_payroll_wage_snapshot.go",
		"1795702103_stock_movement_details.go",
		"1795702102_asset_source.go",
		"1795702101_prune_report_section_accounts.go",
		"1795702100_audit_request_details.go",
		"1795702050_payroll_profile_amounts.go",
		"1795701959_staff_two_factor_enrollment.go",
		"1795701958_payroll_tax_payment_attribution.go",
		"1795701956_payroll_profile_generic_fields.go",
		"1795701955_memorized_report_order.go",
		"1795701954_journal_template_tax_code.go",
		"1795701953_document_void_tracking.go",
		"1795701952_invoice_void_tracking.go",
		"1795701951_company_automation_settings.go",
		"1795701950_invoice_payment_requests.go",
		"1795701854_company_warn_duplicate_bill_no.go",
		"1795701853_sales_order_shipping_fields.go",
		"1795701852_credit_memo_customer_message.go",
		"1795701851_invoice_document_discount.go",
		"1795701850_bill_line_tax_overrides.go",
		"1795701750_new_device_login_link.go",
		"1795701601_item_category_hierarchy.go",
		"1795701600_period_lock_mode.go",
		"1795701553_company_cheque_calibration.go",
		"1795701551_cheque_line_tax_overrides.go",
		"1795701550_phase4_review_tax_payment_locks.go",
		"1795701455_contact_profile_fields.go",
		"1795701454_other_names.go",
		"1795701453_inventory_default_accounts.go",
		"1795701452_payroll_module_switch.go",
		"1795701451_invoice_line_service_date.go",
		"1795701450_staff_sessions.go",
		"1795701401_recurring_soft_deletes.go",
		"1795701400_daily_insights.go",
		"1795701250_employee_portal_password.go",
		"1795701200_admin_support.go",
		"1795701102_inbound_email.go",
		"1795701101_inbox_items.go",
		"1795701100_document_folders.go",
		"1795701000_tenant_backups.go",
		"1795700950_payroll_profile_settings.go",
		"1795700900_opening_balances.go",
		"1795700851_time_off_requests.go",
		"1795700850_payroll_schedules_time_entries.go",
		"1795700840_personal_settings_company_profile.go",
		"1795700750_company_module_features.go",
		"1795700749_company_contact_details.go",
		"1795700700_stripe_connect.go",
		"1795700650_fundraising_membership.go",
		"1795700602_invoice_shipping_fields.go",
		"1795700601_invoice_templates.go",
		"1795700600_form_styles.go",
		"1795700500_budget_scope_and_edit_locks.go",
		"1795700401_mcp_oauth.go",
		"1795700400_mcp_write_proposals.go",
		"1795700304_create_attachments.go",
		"1795700303_bank_statement_original_files.go",
		"1795700302_late_reporting_dimension_lines.go",
		"1795700301_phase4_estimates.go",
		"1795700300_phase4_journal_entry_templates.go",
		"1795700212_company_branding.go",
		"1795700211_document_line_discounts.go",
		"1795700210_reporting_dimensions.go",
		"1795700209_purchase_orders_vendor_credits.go",
		"1795700208_company_settings.go",
		"1795700207_phase4_draft_soft_deletes.go",
		"1795700206_phase4_recurring_edit_locks.go",
		"1795700205_phase4_credit_memo_line_tax.go",
		"1795700204_phase4_document_repost_refunds.go",
		"1795700203_phase4_sales_purchase_transfers.go",
		"1795700202_phase4_credit_memo_edit_locks.go",
		"1795700201_phase4_invoice_edit_locks.go",
		"1795700200_phase4_invoice_customer_po.go",
		"1795700130_document_reconciliation.go",
		"1795700129_sales_receipts.go",
		"1795700128_stock_movement_reversal_links.go",
		"1795700127_report_email_schedules.go",
		"1795700126_saved_reports.go",
		"1795700125_vendor_1099_tracking.go",
		"1795700124_report_budgets.go",
		"1795700123_payroll_accrual_settlements.go",
		"1795700122_payroll_recurring_items.go",
		"1795700121_payroll_run_earnings.go",
		"1795700120_payroll_policy_accruals.go",
		"1795700119_payroll_cheques.go",
		"1795700115_payroll_ytd.go",
		"1795700114_item_components.go",
		"1795700113_stock_adjustment_line_notes.go",
		"1795700112_staff_action_resources.go",
		"1795700111_tax_return_payments.go",
		"1795700110_tax_return_lifecycle.go",
		"1795700109_bill_line_taxes.go",
		"1795700108_currency_revaluations.go",
		"1795700107_payment_funding_currency.go",
		"1795700106_receivables_currency.go",
		"1795700105_recurring_occurrences.go",
		"1795700104_reminder_tiers.go",
		"1795700103_recurring_schedules.go",
		"1795700102_time_off_accrual.go",
		"1795700101_depreciation_drafts.go",
		"1795700100_durable_work.go",
		"1795700038_phase4_bill_payment_multicurrency.go",
		"1795700037_phase4_expense_edit_locks.go",
		"1795700036_phase4_bill_multicurrency.go",
		"1795700035_phase4_expenses.go",
		"1795700034_phase4_bank_rules.go",
		"1795700033_phase4_asset_edit_locks.go",
		"1795700032_phase4_assets.go",
		"1795700031_phase4_banking_item_edit_locks.go",
		"1795700030_phase4_bank_statement_imports.go",
		"1795700029_phase4_v1_banking_fields.go",
		"1795700028_phase4_contact_edit_locks.go",
		"1795700027_phase4_item_defaults.go",
		"1795700026_phase4_contact_defaults.go",
		"1795700025_phase4_master_data_edit_locks.go",
		"1795700024_phase4_account_default_tax_code.go",
		"1795700023_phase4_bank_reconciliations.go",
		"1795700022_phase4_journal_line_tax_code.go",
		"1795700021_phase4_payment_methods.go",
		"1795700020_phase4_tax_code_fields.go",
		"1795700019_phase4_payment_terms.go",
		"1795700018_phase4_exchange_rates.go",
		"1795700017_phase4_asset_category_edit_locks.go",
		"1795700016_phase4_asset_categories.go",
		"1795700015_phase4_edit_locks.go", "1795700014_juniper_tally_legal.go", "1795700013_phase4_schedules.go", "1795700012_phase4_api_keys.go",
	}) {
		t.Fatalf("unexpected Phase 4 rollback order: %v", revertedPhase4)
	}
	for _, name := range []string{"company_api_keys", "ll_schedule_runs", "edit_locks", "exchange_rates", "payment_terms", "payment_methods", "bank_reconciliations", "bank_import_profiles", "bank_statement_imports", "bank_statement_lines", "bank_rules", "expenses", "expense_lines", "company_currencies", "journal_entry_templates", "journal_entry_template_lines"} {
		if _, err := app.FindCollectionByNameOrId(name); err == nil {
			t.Fatalf("%s should be deleted after rollback", name)
		}
	}
	for _, name := range []string{"ll_stripe_oauth_states", "ll_stripe_checkouts"} {
		if _, err := app.FindCollectionByNameOrId(name); err == nil {
			t.Fatalf("%s should be deleted after reverting 1795700700", name)
		}
	}
	for collection, fields := range map[string][]string{
		"companies":         {"stripe_account_id", "stripe_connected_at", "stripe_disconnected_at"},
		"customer_receipts": {"stripe_payment_intent_id", "stripe_fee_cents"},
	} {
		restored, err := app.FindCollectionByNameOrId(collection)
		if err != nil {
			t.Fatal(err)
		}
		for _, field := range fields {
			if restored.Fields.GetByName(field) != nil {
				t.Fatalf("%s.%s should be removed after reverting 1795700700", collection, field)
			}
		}
	}
	companiesAfterBrandingDown, err := app.FindCollectionByNameOrId("companies")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"brand_name", "brand_initials", "brand_text_color", "brand_background_color", "document_logo_max_height", "logo", "document_logo"} {
		if companiesAfterBrandingDown.Fields.GetByName(name) != nil {
			t.Fatalf("companies.%s should be removed after reverting 1795700212", name)
		}
	}
	for _, name := range []string{
		"features_employees", "features_inventory", "features_fixed_assets",
		"features_estimates", "features_sales_orders", "features_purchase_orders",
		"features_recurring_invoices", "features_recurring_bills", "features_classes",
		"features_locations", "features_budgets", "industry",
		"legal_name", "tax_number", "phone", "email", "website",
	} {
		if companiesAfterBrandingDown.Fields.GetByName(name) != nil {
			t.Fatalf("companies.%s should be removed after reverting 1795700750", name)
		}
	}
	usersAfterRollback, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"current_company", "calculator_mode", "escape_goes_back"} {
		if usersAfterRollback.Fields.GetByName(name) != nil {
			t.Fatalf("users.%s should be removed after reverting 1795700840", name)
		}
	}

	for _, name := range []string{"time_entries", "time_off_requests", "payroll_schedules", "time_off_policies"} {
		if _, err := app.FindCollectionByNameOrId(name); err == nil {
			t.Fatalf("%s should be deleted after reverting 1795700851", name)
		}
	}
	if companiesAfterPayrollDown, err := app.FindCollectionByNameOrId("companies"); err != nil {
		t.Fatal(err)
	} else if companiesAfterPayrollDown.Fields.GetByName("payroll_overtime_weekly_threshold_hours") != nil {
		t.Fatal("companies.payroll_overtime_weekly_threshold_hours should be removed after reverting 1795700850")
	}
	if companiesAfterProfileSettingsDown, err := app.FindCollectionByNameOrId("companies"); err != nil {
		t.Fatal(err)
	} else {
		for _, name := range []string{
			"portal_team_calendar", "payroll_contact_name", "payroll_contact_email",
			"payroll_contact_phone", "payroll_work_location",
		} {
			if companiesAfterProfileSettingsDown.Fields.GetByName(name) != nil {
				t.Fatalf("companies.%s should be removed after reverting 1795700950", name)
			}
		}
	}
	if profilesAfterSettingsDown, err := app.FindCollectionByNameOrId("employee_payroll_profiles"); err == nil {
		if profilesAfterSettingsDown.Fields.GetByName("approver") != nil {
			t.Fatal("employee_payroll_profiles.approver should be removed after reverting 1795700950")
		}
	}

	for _, name := range []string{"opening_balance_rows", "opening_balance_states"} {
		if _, err := app.FindCollectionByNameOrId(name); err == nil {
			t.Fatalf("%s should be deleted after reverting 1795700900", name)
		}
	}
	for collection, field := range map[string]string{
		"credit_memos": "is_opening_balance", "deposits": "is_opening_balance",
		"cheques": "is_opening_balance", "journal_entries": "opening_balance_state",
	} {
		record, err := app.FindCollectionByNameOrId(collection)
		if err != nil {
			t.Fatal(err)
		}
		if record.Fields.GetByName(field) != nil {
			t.Fatalf("%s.%s should be removed after reverting 1795700900", collection, field)
		}
	}

	// Verify reverting migration 0011 drops tax and payroll collections.
	reverted0011, err := runner.Down(1)
	if err != nil {
		t.Fatalf("revert migration 0011: %v", err)
	}
	if !slices.Equal(reverted0011, []string{"1795700011_phase3_tax_payroll.go"}) {
		t.Fatalf("reverted migration 0011 = %v", reverted0011)
	}
	for _, name := range []string{"tax_agencies", "tax_codes", "tax_returns", "employee_payroll_profiles", "pay_runs", "pay_run_items"} {
		if _, err := app.FindCollectionByNameOrId(name); err == nil {
			t.Fatalf("%s should be deleted after reverting 0011", name)
		}
	}

	// Verify reverting migration 0010 drops stock_layers and stock_movements.
	reverted0010, err := runner.Down(1)
	if err != nil {
		t.Fatalf("revert migration 0010: %v", err)
	}
	if !slices.Equal(reverted0010, []string{"1795700010_phase3_inventory_layers.go"}) {
		t.Fatalf("reverted migration 0010 = %v", reverted0010)
	}
	for _, name := range []string{"stock_layers", "stock_movements"} {
		if _, err := app.FindCollectionByNameOrId(name); err == nil {
			t.Fatalf("%s should be deleted after reverting 0010", name)
		}
	}

	// Verify reverting migration 0009 drops ll_jobs and data_migration_runs.fencing_token.
	reverted0009, err := runner.Down(1)
	if err != nil {
		t.Fatalf("revert migration 0009: %v", err)
	}
	if !slices.Equal(reverted0009, []string{"1795700009_phase5_jobs.go"}) {
		t.Fatalf("reverted migration 0009 = %v", reverted0009)
	}
	if _, err := app.FindCollectionByNameOrId("ll_jobs"); err == nil {
		t.Fatal("ll_jobs should be deleted after reverting 0009")
	}

	// Verify reverting migration 0008 drops sub-ledger collections and journal_lines.contact.
	reverted0008, err := runner.Down(1)
	if err != nil {
		t.Fatalf("revert migration 0008: %v", err)
	}
	if !slices.Equal(reverted0008, []string{"1795700008_phase5_subledgers.go"}) {
		t.Fatalf("reverted migration 0008 = %v", reverted0008)
	}
	for _, name := range []string{"contacts", "items", "invoices", "bills", "cheques", "deposits", "assets", "stock_adjustments"} {
		if _, err := app.FindCollectionByNameOrId(name); err == nil {
			t.Fatalf("%s should be deleted after reverting 0008", name)
		}
	}

	// Verify reverting migration 0007 drops QuickBooks wizard & upload collections.
	reverted0007, err := runner.Down(1)
	if err != nil {
		t.Fatalf("revert migration 0007: %v", err)
	}
	if !slices.Equal(reverted0007, []string{"1795700007_phase5_quickbooks_wizard.go"}) {
		t.Fatalf("reverted migration 0007 = %v", reverted0007)
	}
	for _, name := range []string{"data_migration_runs", "ll_quickbooks_uploads"} {
		if _, err := app.FindCollectionByNameOrId(name); err == nil {
			t.Fatalf("%s should be deleted after reverting 0007", name)
		}
	}

	// Verify reverting migration 0006 drops audit triggers, hash-chain fields,
	// and unique chain indexes while keeping ll_audit_rows locked and intact.
	reverted0006, err := runner.Down(1)
	if err != nil {
		t.Fatalf("revert migration 0006: %v", err)
	}
	if !slices.Equal(reverted0006, []string{"1795700006_phase2_audit.go"}) {
		t.Fatalf("reverted migration 0006 = %v", reverted0006)
	}
	auditAfterDown0006, err := app.FindCollectionByNameOrId(audit.CollectionAuditRows)
	if err != nil {
		t.Fatalf("ll_audit_rows must remain after reverting 0006: %v", err)
	}
	if auditAfterDown0006.ListRule != nil || auditAfterDown0006.ViewRule != nil ||
		auditAfterDown0006.CreateRule != nil || auditAfterDown0006.UpdateRule != nil ||
		auditAfterDown0006.DeleteRule != nil {
		t.Fatal("ll_audit_rows must stay locked after reverting 0006")
	}
	for _, name := range []string{"sequence", "envelope_version", "previous_hash", "hash_input", "row_hash"} {
		if auditAfterDown0006.Fields.GetByName(name) != nil {
			t.Fatalf("ll_audit_rows.%s should be removed after reverting 0006", name)
		}
	}
	if companyRel, ok := auditAfterDown0006.Fields.GetByName("company").(*core.RelationField); !ok || companyRel.Required || companyRel.CascadeDelete {
		t.Fatalf("ll_audit_rows.company after reverting 0006 = %#v, want optional non-cascading relation", auditAfterDown0006.Fields.GetByName("company"))
	}
	for _, trig := range []string{audit.TriggerNoUpdate, audit.TriggerNoDelete, audit.TriggerInsertGuard} {
		if hasSQLiteTrigger(t, app, trig) {
			t.Fatalf("trigger %q should be dropped after reverting 0006", trig)
		}
	}

	// Verify reverting migration 0005 drops posting collections and company date fields.
	reverted0005, err := runner.Down(1)
	if err != nil {
		t.Fatalf("revert migration 0005: %v", err)
	}
	if !slices.Equal(reverted0005, []string{"1795700005_phase2_posting.go"}) {
		t.Fatalf("reverted migration 0005 = %v", reverted0005)
	}
	for _, name := range []string{"accounts", "journal_entries", "journal_lines", "ll_sequences", "ll_command_results", "ll_outbox"} {
		if _, err := app.FindCollectionByNameOrId(name); err == nil {
			t.Fatalf("%s should be deleted after reverting 0005", name)
		}
	}
	companiesAfterDown, err := app.FindCollectionByNameOrId("companies")
	if err != nil {
		t.Fatal(err)
	}
	if companiesAfterDown.Fields.GetByName("lock_date") != nil || companiesAfterDown.Fields.GetByName("warn_date") != nil {
		t.Fatal("companies lock_date and warn_date should be removed after reverting 0005")
	}
	if _, err := app.FindCollectionByNameOrId("ll_audit_rows"); err != nil {
		t.Fatalf("ll_audit_rows must remain after reverting 0005: %v", err)
	}

	// Verify reverting migration 0004 alone drops company_nav_summaries and re-locks user_preferences.
	reverted0004, err := runner.Down(1)
	if err != nil {
		t.Fatalf("revert migration 0004: %v", err)
	}
	if !slices.Equal(reverted0004, []string{"1795700004_phase1_access_policy.go"}) {
		t.Fatalf("reverted migration 0004 = %v", reverted0004)
	}
	if _, err := app.FindCollectionByNameOrId("company_nav_summaries"); err == nil {
		t.Fatal("company_nav_summaries should be deleted after reverting 0004")
	}
	relockedPrefs, err := app.FindCollectionByNameOrId("user_preferences")
	if err != nil {
		t.Fatal(err)
	}
	if relockedPrefs.ListRule != nil || relockedPrefs.ViewRule != nil || relockedPrefs.CreateRule != nil || relockedPrefs.UpdateRule != nil || relockedPrefs.DeleteRule != nil {
		t.Fatal("user_preferences rules should be nil after reverting 0004")
	}

	// Verify clean Down() of remaining migrations and full Up() round-trip.
	reverted, err := runner.Down(3)
	if err != nil {
		t.Fatalf("revert remaining app migrations: %v", err)
	}
	if len(reverted) != 3 {
		t.Fatalf("reverted %d remaining migrations, want 3: %v", len(reverted), reverted)
	}
	if _, err := app.FindCollectionByNameOrId("ll_auth_challenge_reservations"); err == nil {
		t.Fatal("ll_auth_challenge_reservations should be deleted after Down")
	}

	restored, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	if restored.Fields.GetByName("avatar") == nil || restored.Fields.GetByName("name").(*core.TextField).Required ||
		!slices.Equal(restored.Indexes, original.Indexes) || restored.OTP != original.OTP ||
		restored.MFA != original.MFA || restored.AuthToken.Duration != original.AuthToken.Duration ||
		restored.FileToken.Duration != original.FileToken.Duration ||
		restored.VerificationTemplate != original.VerificationTemplate || restored.ResetPasswordTemplate != original.ResetPasswordTemplate ||
		restored.ConfirmEmailChangeTemplate != original.ConfirmEmailChangeTemplate || app.Settings().Batch.Enabled != batchEnabled {
		t.Fatal("Down did not restore native users or batch defaults")
	}

	reappliedAfterDown, err := runner.Up()
	if err != nil {
		t.Fatalf("re-apply app migrations after Down: %v", err)
	}
	if !slices.Equal(reappliedAfterDown, wantOrder) {
		t.Fatalf("re-applied migrations after Down = %v, want %v", reappliedAfterDown, wantOrder)
	}
}

func assertPhase2PostingSchema(t *testing.T, app *core.BaseApp) {
	t.Helper()

	const maxSafe = float64(9007199254740991)
	locked := []string{"accounts", "journal_entries", "journal_lines", "ll_sequences", "ll_command_results", "ll_outbox"}
	for _, name := range locked {
		col, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			t.Fatalf("find locked collection %q: %v", name, err)
		}
		if col.ListRule != nil || col.ViewRule != nil || col.CreateRule != nil || col.UpdateRule != nil || col.DeleteRule != nil {
			t.Fatalf("collection %q must have all API rules locked", name)
		}
	}

	companies, err := app.FindCollectionByNameOrId("companies")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"lock_date", "warn_date"} {
		field, ok := companies.Fields.GetByName(name).(*core.TextField)
		if !ok || field.Required || field.Pattern != `^[0-9]{4}-[0-9]{2}-[0-9]{2}$` || field.Max != 10 {
			t.Fatalf("companies.%s = %#v, want optional ISO date text", name, companies.Fields.GetByName(name))
		}
	}

	accounts, err := app.FindCollectionByNameOrId("accounts")
	if err != nil {
		t.Fatal(err)
	}
	balance, ok := accounts.Fields.GetByName("normal_balance").(*core.SelectField)
	if !ok || !slices.Equal(balance.Values, []string{"debit", "credit"}) || !balance.Required {
		t.Fatalf("accounts.normal_balance = %#v", accounts.Fields.GetByName("normal_balance"))
	}
	active, ok := accounts.Fields.GetByName("is_active").(*core.BoolField)
	if !ok || active.Required {
		t.Fatal("accounts.is_active must be an optional bool so inactive accounts remain valid")
	}
	if accounts.Fields.GetByName("deleted_at") == nil || accounts.Fields.GetByName("parent") == nil {
		t.Fatal("accounts must store deleted_at and a parent relation")
	}
	parent, ok := accounts.Fields.GetByName("parent").(*core.RelationField)
	if !ok || parent.CascadeDelete || parent.CollectionId != accounts.Id || parent.Required {
		t.Fatalf("accounts.parent = %#v", parent)
	}
	for _, absent := range []string{"report_section"} {
		if accounts.Fields.GetByName(absent) != nil {
			t.Fatalf("accounts.%s should stay deferred", absent)
		}
	}
	accountTaxCodes, err := app.FindCollectionByNameOrId("tax_codes")
	if err != nil {
		t.Fatal(err)
	}
	defaultTax, ok := accounts.Fields.GetByName("default_tax_code").(*core.RelationField)
	if !ok || defaultTax.Required || defaultTax.CascadeDelete || defaultTax.MaxSelect != 1 || defaultTax.CollectionId != accountTaxCodes.Id {
		t.Fatalf("accounts.default_tax_code = %#v", accounts.Fields.GetByName("default_tax_code"))
	}
	assertHasIndexContaining(t, accounts, "idx_accounts_company_default_tax_code")
	assertNumber(t, accounts, "public_id", 1, maxSafe, true, true)
	assertNumber(t, accounts, "balance_cents", -maxSafe, maxSafe, true, false)
	assertHasIndexContaining(t, accounts, "idx_accounts_public_id")
	assertHasIndexContaining(t, accounts, "idx_accounts_company_code")
	assertHasIndexContaining(t, accounts, "idx_accounts_company_type")
	assertHasIndexContaining(t, accounts, "idx_accounts_company_subtype")

	journals, err := app.FindCollectionByNameOrId("journal_entries")
	if err != nil {
		t.Fatal(err)
	}
	assertNumber(t, journals, "revision", 1, maxSafe, true, true)
	assertNumber(t, journals, "source_public_id", 0, maxSafe, true, false)
	for _, name := range []string{"posted_by_user", "voided_by_user", "reversed_by_entry", "reverses_entry"} {
		rel, ok := journals.Fields.GetByName(name).(*core.RelationField)
		if !ok || rel.Required || rel.CascadeDelete || rel.MaxSelect != 1 {
			t.Fatalf("journal_entries.%s = %#v", name, journals.Fields.GetByName(name))
		}
	}
	reverses, _ := journals.Fields.GetByName("reverses_entry").(*core.RelationField)
	reversedBy, _ := journals.Fields.GetByName("reversed_by_entry").(*core.RelationField)
	if reverses.CollectionId != journals.Id || reversedBy.CollectionId != journals.Id {
		t.Fatal("journal reversal relations must target journal_entries")
	}
	if journals.Fields.GetByName("posted_at") == nil || journals.Fields.GetByName("voided_at") == nil {
		t.Fatal("journal_entries must store posted_at and voided_at")
	}
	recurring, err := app.FindCollectionByNameOrId("recurring_journal_entries")
	if err != nil {
		t.Fatal(err)
	}
	link, ok := journals.Fields.GetByName("recurring_journal_entry").(*core.RelationField)
	if !ok || link.CollectionId != recurring.Id || link.Required || link.CascadeDelete || link.MaxSelect != 1 {
		t.Fatalf("journal_entries.recurring_journal_entry = %#v", link)
	}
	assertHasIndexContaining(t, journals, "idx_journal_entries_public_id")
	assertHasIndexContaining(t, journals, "idx_journal_entries_company_public_id")
	assertHasIndexContaining(t, journals, "idx_journal_entries_company_entry_no")
	assertHasIndexContaining(t, journals, "`source_external_id` != ''")
	assertHasIndexContaining(t, journals, "idx_journal_entries_company_entry_date")
	assertHasIndexContaining(t, journals, "idx_journal_entries_company_source")

	lines, err := app.FindCollectionByNameOrId("journal_lines")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := lines.Fields.GetByName("cleared_at").(*core.DateField); !ok {
		t.Fatal("journal_lines.cleared_at must be a date field")
	}
	assertNumber(t, lines, "debit_cents", 0, maxSafe, true, false)
	assertNumber(t, lines, "credit_cents", 0, maxSafe, true, false)
	assertNumber(t, lines, "line_order", 0, 65535, true, false)
	companyRel, ok := lines.Fields.GetByName("company").(*core.RelationField)
	if !ok || !companyRel.Required || companyRel.CascadeDelete {
		t.Fatal("journal_lines.company must be a required non-cascading relation")
	}
	taxCodes, err := app.FindCollectionByNameOrId("tax_codes")
	if err != nil {
		t.Fatal(err)
	}
	taxCodeRel, ok := lines.Fields.GetByName("tax_code").(*core.RelationField)
	if !ok || taxCodeRel.Required || taxCodeRel.CascadeDelete || taxCodeRel.MaxSelect != 1 || taxCodeRel.CollectionId != taxCodes.Id {
		t.Fatal("journal_lines.tax_code must be an optional non-cascading tax code relation")
	}
	assertHasIndexContaining(t, lines, "idx_journal_lines_company_tax_code")
	reconciliations, err := app.FindCollectionByNameOrId("bank_reconciliations")
	if err != nil {
		t.Fatal(err)
	}
	reconciliationRel, ok := lines.Fields.GetByName("bank_reconciliation").(*core.RelationField)
	if !ok || reconciliationRel.Required || reconciliationRel.CascadeDelete || reconciliationRel.MaxSelect != 1 || reconciliationRel.CollectionId != reconciliations.Id {
		t.Fatal("journal_lines.bank_reconciliation must be an optional non-cascading reconciliation relation")
	}
	assertHasIndexContaining(t, lines, "idx_journal_lines_company_bank_reconciliation")
	for _, dimension := range []string{"class", "location", "fund"} {
		field, ok := lines.Fields.GetByName(dimension).(*core.RelationField)
		if !ok || field.Required || field.MaxSelect != 1 {
			t.Fatalf("journal_lines.%s must be an optional single relation, got %#v", dimension, lines.Fields.GetByName(dimension))
		}
	}
	assertHasIndexContaining(t, lines, "idx_journal_lines_public_id")
	assertHasIndexContaining(t, lines, "idx_journal_lines_account_entry")
	assertHasIndexContaining(t, lines, "idx_journal_lines_company_entry_order")
	assertHasIndexContaining(t, lines, "idx_journal_lines_company_account_posted_date")

	sequences, err := app.FindCollectionByNameOrId("ll_sequences")
	if err != nil {
		t.Fatal(err)
	}
	scope, ok := sequences.Fields.GetByName("scope").(*core.TextField)
	if !ok || !scope.Required {
		t.Fatal("ll_sequences.scope must be required text")
	}
	assertNumber(t, sequences, "value", 0, maxSafe, true, false)
	assertHasIndexContaining(t, sequences, "idx_ll_sequences_scope")

	results, err := app.FindCollectionByNameOrId("ll_command_results")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"actor_id", "operation", "key", "request_hash"} {
		field, ok := results.Fields.GetByName(name).(*core.TextField)
		if !ok || !field.Required {
			t.Fatalf("ll_command_results.%s must be required text", name)
		}
	}
	if _, ok := results.Fields.GetByName("result").(*core.JSONField); !ok {
		t.Fatal("ll_command_results.result must be JSON")
	}
	assertHasIndexContaining(t, results, "idx_ll_command_results_scope")

	outbox, err := app.FindCollectionByNameOrId("ll_outbox")
	if err != nil {
		t.Fatal(err)
	}
	state, ok := outbox.Fields.GetByName("state").(*core.SelectField)
	if !ok || state.Required || !slices.Equal(state.Values, []string{"pending", "leased", "delivered", "failed", "cancelled"}) {
		t.Fatalf("ll_outbox.state = %#v", outbox.Fields.GetByName("state"))
	}
	if _, ok := outbox.Fields.GetByName("payload").(*core.JSONField); !ok {
		t.Fatal("ll_outbox.payload must be JSON")
	}
	dedupe, ok := outbox.Fields.GetByName("dedupe_key").(*core.TextField)
	if !ok || !dedupe.Required {
		t.Fatal("ll_outbox.dedupe_key must be required")
	}
	assertHasIndexContaining(t, outbox, "idx_ll_outbox_dedupe_key")
}

func assertPhase2AuditSchema(t *testing.T, app *core.BaseApp) {
	t.Helper()

	col, err := app.FindCollectionByNameOrId(audit.CollectionAuditRows)
	if err != nil {
		t.Fatalf("find %s collection: %v", audit.CollectionAuditRows, err)
	}
	if col.ListRule != nil || col.ViewRule != nil || col.CreateRule != nil || col.UpdateRule != nil || col.DeleteRule != nil {
		t.Fatalf("%s must keep all API rules locked", audit.CollectionAuditRows)
	}

	companyRel, ok := col.Fields.GetByName("company").(*core.RelationField)
	if !ok || !companyRel.Required || companyRel.CascadeDelete || companyRel.MaxSelect != 1 {
		t.Fatalf("%s.company = %#v, want required single non-cascading relation", audit.CollectionAuditRows, col.Fields.GetByName("company"))
	}

	assertNumber(t, col, "sequence", 1, float64(audit.MaxSafeInt), true, true)
	assertNumber(t, col, "envelope_version", 1, float64(audit.MaxEnvelopeVersion), true, true)

	for _, name := range []string{"previous_hash", "row_hash"} {
		f, ok := col.Fields.GetByName(name).(*core.TextField)
		if !ok || !f.Required || f.Min != 64 || f.Max != 64 || f.Pattern != `^[0-9a-f]{64}$` {
			t.Fatalf("%s.%s = %#v, want required 64-char hex text", audit.CollectionAuditRows, name, col.Fields.GetByName(name))
		}
	}
	hashInput, ok := col.Fields.GetByName("hash_input").(*core.TextField)
	if !ok || !hashInput.Required || hashInput.Max != audit.MaxHashInputBytes {
		t.Fatalf("%s.hash_input = %#v, want required text max=%d", audit.CollectionAuditRows, col.Fields.GetByName("hash_input"), audit.MaxHashInputBytes)
	}

	assertHasIndexContaining(t, col, audit.IndexCompanySequence)
	assertHasIndexContaining(t, col, audit.IndexCompanyRowHash)

	for _, trig := range []string{audit.TriggerNoUpdate, audit.TriggerNoDelete, audit.TriggerInsertGuard} {
		if !hasSQLiteTrigger(t, app, trig) {
			t.Fatalf("missing SQLite trigger %q on %s", trig, audit.CollectionAuditRows)
		}
	}
}

func hasSQLiteTrigger(t *testing.T, app *core.BaseApp, name string) bool {
	t.Helper()
	var count int
	if err := app.DB().NewQuery(
		"SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name = {:name}",
	).Bind(dbx.Params{"name": name}).Row(&count); err != nil {
		t.Fatalf("query sqlite_master for trigger %q: %v", name, err)
	}
	return count == 1
}

func TestPhase2PostingValidationAndLockedAPI(t *testing.T) {
	app := newFreshApp(t)
	runner := core.NewMigrationsRunner(app, core.AppMigrations)
	if _, err := runner.Up(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	if err := app.ReloadCachedCollections(); err != nil {
		t.Fatalf("reload cached collections: %v", err)
	}

	companies, err := app.FindCollectionByNameOrId("companies")
	if err != nil {
		t.Fatal(err)
	}
	company := core.NewRecord(companies)
	company.Set("name", "Posting Co")
	company.Set("slug", "posting-co")
	company.Set("fiscal_year_start_month", 1)
	company.Set("active", true)
	company.Set("lock_date", "2026-11-26")
	company.Set("warn_date", "2026-11-01")
	if err := app.Save(company); err != nil {
		t.Fatalf("save company dates: %v", err)
	}
	company.Set("lock_date", "2026-11-26T00:00:00Z")
	if err := app.Save(company); err == nil {
		t.Fatal("lock_date accepted a timestamp instead of ISO date text")
	}
	company.Set("lock_date", "2026-11-26")

	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	staff := core.NewRecord(users)
	staff.Set("name", "Poster")
	staff.SetEmail("poster@example.test")
	staff.SetPassword("CorrectHorseBattery9!")
	staff.Set("active", true)
	staff.SetVerified(true)
	if err := app.Save(staff); err != nil {
		t.Fatalf("save staff: %v", err)
	}

	accountsCol, err := app.FindCollectionByNameOrId("accounts")
	if err != nil {
		t.Fatal(err)
	}
	account := core.NewRecord(accountsCol)
	account.Set("public_id", 1)
	account.Set("company", company.Id)
	account.Set("code", "1000")
	account.Set("name", "Bank")
	account.Set("type", "asset")
	account.Set("subtype", "bank")
	account.Set("normal_balance", "debit")
	account.Set("is_active", true)
	if err := app.Save(account); err != nil {
		t.Fatalf("save account: %v", err)
	}
	if !account.GetBool("is_active") {
		t.Fatal("saved account should keep the explicit active flag")
	}
	child := core.NewRecord(accountsCol)
	child.Set("public_id", 2)
	child.Set("company", company.Id)
	child.Set("parent", account.Id)
	child.Set("code", "1100")
	child.Set("name", "Operating")
	child.Set("type", "asset")
	child.Set("subtype", "bank")
	child.Set("normal_balance", "debit")
	child.Set("is_active", true)
	if err := app.Save(child); err != nil {
		t.Fatalf("save child account: %v", err)
	}
	child.Set("normal_balance", "left")
	if err := app.Save(child); err == nil {
		t.Fatal("normal_balance accepted a value outside debit/credit")
	}
	child.Set("normal_balance", "debit")
	child.Set("balance_cents", float64(int64(1)<<53))
	if err := app.Save(child); err == nil {
		t.Fatal("balance_cents accepted a value above 2^53-1")
	}

	journalsCol, err := app.FindCollectionByNameOrId("journal_entries")
	if err != nil {
		t.Fatal(err)
	}
	entry := core.NewRecord(journalsCol)
	entry.Set("public_id", 1)
	entry.Set("company", company.Id)
	entry.Set("entry_no", "JE-1")
	entry.Set("entry_date", "2026-11-26")
	entry.Set("revision", 1)
	entry.Set("posted_by_user", staff.Id)
	entry.Set("posted_at", time.Date(2026, 11, 26, 15, 0, 0, 0, time.UTC))
	if err := app.Save(entry); err != nil {
		t.Fatalf("save journal: %v", err)
	}
	entry.Set("revision", 0)
	if err := app.Save(entry); err == nil {
		t.Fatal("journal revision accepted 0")
	}
	entry.Set("revision", 1)
	reversal := core.NewRecord(journalsCol)
	reversal.Set("public_id", 2)
	reversal.Set("company", company.Id)
	reversal.Set("entry_no", "JE-2")
	reversal.Set("entry_date", "2026-11-26")
	reversal.Set("revision", 1)
	reversal.Set("reverses_entry", entry.Id)
	reversal.Set("voided_by_user", staff.Id)
	reversal.Set("voided_at", time.Date(2026, 11, 26, 16, 0, 0, 0, time.UTC))
	if err := app.Save(reversal); err != nil {
		t.Fatalf("save reversal: %v", err)
	}
	entry.Set("reversed_by_entry", reversal.Id)
	if err := app.Save(entry); err != nil {
		t.Fatalf("link reversed_by_entry: %v", err)
	}
	blankExternal := core.NewRecord(journalsCol)
	blankExternal.Set("public_id", 3)
	blankExternal.Set("company", company.Id)
	blankExternal.Set("entry_no", "JE-3")
	blankExternal.Set("entry_date", "2026-11-26")
	blankExternal.Set("revision", 1)
	if err := app.Save(blankExternal); err != nil {
		t.Fatalf("second blank source_external_id should be allowed: %v", err)
	}
	dupExternal := core.NewRecord(journalsCol)
	dupExternal.Set("public_id", 4)
	dupExternal.Set("company", company.Id)
	dupExternal.Set("entry_no", "JE-4")
	dupExternal.Set("entry_date", "2026-11-26")
	dupExternal.Set("revision", 1)
	dupExternal.Set("source_external_id", "qb-1")
	if err := app.Save(dupExternal); err != nil {
		t.Fatalf("save source fingerprint: %v", err)
	}
	dupExternalAgain := core.NewRecord(journalsCol)
	dupExternalAgain.Set("public_id", 5)
	dupExternalAgain.Set("company", company.Id)
	dupExternalAgain.Set("entry_no", "JE-5")
	dupExternalAgain.Set("entry_date", "2026-11-26")
	dupExternalAgain.Set("revision", 1)
	dupExternalAgain.Set("source_external_id", "qb-1")
	if err := app.Save(dupExternalAgain); err == nil {
		t.Fatal("duplicate source_external_id was accepted")
	}

	linesCol, err := app.FindCollectionByNameOrId("journal_lines")
	if err != nil {
		t.Fatal(err)
	}
	line := core.NewRecord(linesCol)
	line.Set("public_id", 1)
	line.Set("journal_entry", entry.Id)
	line.Set("account", account.Id)
	line.Set("company", company.Id)
	line.Set("debit_cents", 100)
	line.Set("credit_cents", 0)
	line.Set("cleared_at", time.Date(2026, 11, 26, 17, 0, 0, 0, time.UTC))
	if err := app.Save(line); err != nil {
		t.Fatalf("save journal line: %v", err)
	}
	line.Set("debit_cents", -1)
	if err := app.Save(line); err == nil {
		t.Fatal("debit_cents accepted a negative amount")
	}
	line.Set("debit_cents", 1.5)
	if err := app.Save(line); err == nil {
		t.Fatal("debit_cents accepted a fractional amount")
	}

	seqCol, err := app.FindCollectionByNameOrId("ll_sequences")
	if err != nil {
		t.Fatal(err)
	}
	seq := core.NewRecord(seqCol)
	seq.Set("scope", "journal_entries.public_id")
	seq.Set("value", 5)
	if err := app.Save(seq); err != nil {
		t.Fatalf("save sequence: %v", err)
	}
	dupSeq := core.NewRecord(seqCol)
	dupSeq.Set("scope", "journal_entries.public_id")
	dupSeq.Set("value", 5)
	if err := app.Save(dupSeq); err == nil {
		t.Fatal("duplicate sequence scope was accepted")
	}
	seq.Set("value", -1)
	if err := app.Save(seq); err == nil {
		t.Fatal("sequence value accepted a negative integer")
	}

	resultsCol, err := app.FindCollectionByNameOrId("ll_command_results")
	if err != nil {
		t.Fatal(err)
	}
	result := core.NewRecord(resultsCol)
	result.Set("company", company.Id)
	result.Set("actor_id", staff.Id)
	result.Set("operation", "journal.create")
	result.Set("key", "idem-1")
	result.Set("request_hash", "abc123")
	result.Set("result", map[string]any{"ok": true})
	if err := app.Save(result); err != nil {
		t.Fatalf("save command result: %v", err)
	}
	dupResult := core.NewRecord(resultsCol)
	dupResult.Set("company", company.Id)
	dupResult.Set("actor_id", staff.Id)
	dupResult.Set("operation", "journal.create")
	dupResult.Set("key", "idem-1")
	dupResult.Set("request_hash", "different")
	dupResult.Set("result", map[string]any{"ok": false})
	if err := app.Save(dupResult); err == nil {
		t.Fatal("duplicate command result key was accepted")
	}

	outboxCol, err := app.FindCollectionByNameOrId("ll_outbox")
	if err != nil {
		t.Fatal(err)
	}
	outbox := core.NewRecord(outboxCol)
	outbox.Set("company", company.Id)
	outbox.Set("kind", "journal.posted")
	outbox.Set("dedupe_key", "journal:1:posted")
	outbox.Set("payload", map[string]any{"public_id": 1})
	outbox.Set("state", "pending")
	if err := app.Save(outbox); err != nil {
		t.Fatalf("save outbox: %v", err)
	}
	outbox.Set("state", "not-a-state")
	if err := app.Save(outbox); err == nil {
		t.Fatal("outbox state accepted an unknown value")
	}
	dupOutbox := core.NewRecord(outboxCol)
	dupOutbox.Set("company", company.Id)
	dupOutbox.Set("kind", "journal.posted")
	dupOutbox.Set("dedupe_key", "journal:1:posted")
	dupOutbox.Set("payload", map[string]any{"public_id": 1})
	if err := app.Save(dupOutbox); err == nil {
		t.Fatal("duplicate outbox dedupe_key was accepted")
	}

	router, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	mux, err := router.BuildMux()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"accounts", "journal_entries", "journal_lines", "ll_sequences", "ll_command_results", "ll_outbox"} {
		req := httptest.NewRequest(http.MethodGet, "/api/collections/"+name+"/records", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden && rec.Code != http.StatusUnauthorized {
			t.Fatalf("guest list %s status=%d body=%s", name, rec.Code, rec.Body.String())
		}
	}
}

func assertNumber(t *testing.T, col *core.Collection, name string, minValue, maxValue float64, onlyInt, required bool) {
	t.Helper()
	field, ok := col.Fields.GetByName(name).(*core.NumberField)
	if !ok {
		t.Fatalf("%s.%s must be a NumberField", col.Name, name)
	}
	if field.OnlyInt != onlyInt || field.Required != required || field.Min == nil || field.Max == nil || *field.Min != minValue || *field.Max != maxValue {
		t.Fatalf("%s.%s bounds onlyInt=%v required=%v min=%v max=%v, want onlyInt=%v required=%v min=%v max=%v",
			col.Name, name, field.OnlyInt, field.Required, field.Min, field.Max, onlyInt, required, minValue, maxValue)
	}
}

func assertHasIndexContaining(t *testing.T, col *core.Collection, needle string) {
	t.Helper()
	for _, idx := range col.Indexes {
		if strings.Contains(idx, needle) {
			return
		}
	}
	t.Fatalf("collection %q missing index containing %q; indexes=%v", col.Name, needle, col.Indexes)
}
