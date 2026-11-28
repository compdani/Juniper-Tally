package migrations

import (
	"fmt"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/dbutils"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

const (
	// IdentityDataVersion identifies the bootstrap data contract expected by the binary.
	IdentityDataVersion        = 1
	staffTokenDurationSeconds  = 8 * 60 * 60 // 8 hours
	portalTokenDurationSeconds = 60 * 60     // 1 hour
	challengeDurationSeconds   = 5 * 60      // 5 minutes for OTP and MFA
	fileTokenDurationSeconds   = 5 * 60      // 5 minutes
	resetTokenDurationSeconds  = 30 * 60     // 30 minutes
	emailChangeDurationSeconds = 30 * 60     // 30 minutes
	verifyTokenDurationSeconds = 24 * 60 * 60
	otpLength                  = 8
)

var supportedLocales = []string{"en", "fr"}

func init() {
	m.Register(func(txApp core.App) error {
		if err := createSiteSettingsCollection(txApp); err != nil {
			return fmt.Errorf("create site_settings collection: %w", err)
		}

		if err := configureUsersCollection(txApp); err != nil {
			return fmt.Errorf("configure users collection: %w", err)
		}

		if err := createPortalAuthCollection(txApp, "customer_portal_accounts"); err != nil {
			return fmt.Errorf("create customer_portal_accounts collection: %w", err)
		}

		if err := createPortalAuthCollection(txApp, "employee_portal_accounts"); err != nil {
			return fmt.Errorf("create employee_portal_accounts collection: %w", err)
		}

		// Disable native batch requests for this release (migration plan item 13).
		settings := txApp.Settings()
		if settings.Batch.Enabled {
			settings.Batch.Enabled = false
			if err := txApp.Save(settings); err != nil {
				return fmt.Errorf("disable native batch API: %w", err)
			}
		}

		return nil
	}, func(txApp core.App) error {
		for _, name := range []string{"employee_portal_accounts", "customer_portal_accounts"} {
			if col, err := txApp.FindCollectionByNameOrId(name); err == nil && col != nil {
				if err := txApp.Delete(col); err != nil {
					return fmt.Errorf("delete %s collection: %w", name, err)
				}
			}
		}

		if users, err := txApp.FindCollectionByNameOrId("users"); err == nil && users != nil {
			ownerRule := "id = @request.auth.id"
			users.ListRule = types.Pointer(ownerRule)
			users.ViewRule = types.Pointer(ownerRule)
			users.CreateRule = types.Pointer("")
			users.UpdateRule = types.Pointer(ownerRule)
			users.DeleteRule = types.Pointer(ownerRule)
			defaults := core.NewAuthCollection(users.Name, users.Id)
			users.AuthRule = defaults.AuthRule
			users.ManageRule = defaults.ManageRule
			users.MFA = defaults.MFA
			users.OTP = defaults.OTP
			users.AuthAlert = defaults.AuthAlert
			users.PasswordAuth = defaults.PasswordAuth
			users.OAuth2 = defaults.OAuth2
			users.OAuth2.MappedFields.Name = "name"
			users.OAuth2.MappedFields.AvatarURL = "avatar"
			users.AuthToken.Duration = defaults.AuthToken.Duration
			users.FileToken.Duration = defaults.FileToken.Duration
			users.PasswordResetToken.Duration = defaults.PasswordResetToken.Duration
			users.EmailChangeToken.Duration = defaults.EmailChangeToken.Duration
			users.VerificationToken.Duration = defaults.VerificationToken.Duration
			users.VerificationTemplate = defaults.VerificationTemplate
			users.ResetPasswordTemplate = defaults.ResetPasswordTemplate
			users.ConfirmEmailChangeTemplate = defaults.ConfirmEmailChangeTemplate
			users.Indexes = defaults.Indexes
			users.Fields.GetByName("name").(*core.TextField).Required = false
			users.Fields.GetByName(core.FieldNamePassword).(*core.PasswordField).Min = defaults.Fields.GetByName(core.FieldNamePassword).(*core.PasswordField).Min
			users.Fields.Add(&core.FileField{
				Name: "avatar", MaxSelect: 1,
				MimeTypes: []string{"image/jpeg", "image/png", "image/svg+xml", "image/gif", "image/webp"},
			})
			for _, fieldName := range []string{"active", "site_admin", "locale", "disabled_at", "disabled_reason"} {
				users.Fields.RemoveByName(fieldName)
			}
			if err := txApp.Save(users); err != nil {
				return fmt.Errorf("revert users collection: %w", err)
			}
		}

		if siteSettings, err := txApp.FindCollectionByNameOrId("site_settings"); err == nil && siteSettings != nil {
			original, err := txApp.FindFirstRecordByFilter(siteSettings, "key = 'native_batch_before_identity'")
			if err != nil {
				return fmt.Errorf("read previous batch setting: %w", err)
			}
			settings := txApp.Settings()
			if settings.Batch.Enabled != original.GetBool("enabled") {
				settings.Batch.Enabled = original.GetBool("enabled")
				if err := txApp.Save(settings); err != nil {
					return fmt.Errorf("restore previous batch setting: %w", err)
				}
			}
			if err := txApp.Delete(siteSettings); err != nil {
				return fmt.Errorf("delete site_settings collection: %w", err)
			}
		}

		return nil
	})
}

func createSiteSettingsCollection(txApp core.App) error {
	col := core.NewBaseCollection("site_settings")
	// All API rules remain locked (nil) — superuser/server only.
	col.Fields.Add(
		&core.TextField{
			Name:     "key",
			Required: true,
			Max:      100,
		},
		&core.BoolField{
			Name: "enabled",
		},
		&core.JSONField{
			Name:    "value",
			MaxSize: 65536,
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
	col.AddIndex("idx_site_settings_key", true, "`key`", "")

	if err := txApp.Save(col); err != nil {
		return err
	}

	// Default public registration closed until an operator explicitly opens it (plan item 11).
	defaults := []struct {
		key     string
		enabled bool
		value   any
	}{
		{key: "registrations_enabled", enabled: false, value: false},
		{key: "maintenance_mode", enabled: false, value: false},
		{key: "data_version", enabled: true, value: IdentityDataVersion},
		{key: "native_batch_before_identity", enabled: txApp.Settings().Batch.Enabled},
	}

	for _, d := range defaults {
		rec := core.NewRecord(col)
		rec.Set("key", d.key)
		rec.Set("enabled", d.enabled)
		rec.Set("value", d.value)
		if err := txApp.Save(rec); err != nil {
			return fmt.Errorf("seed site_settings %q: %w", d.key, err)
		}
	}

	return nil
}

func configureUsersCollection(txApp core.App) error {
	users, err := txApp.FindCollectionByNameOrId("users")
	if err != nil || users == nil {
		users = core.NewAuthCollection("users", "_pb_users_auth_")
	}

	// Ensure staff profile & server-controlled policy fields.
	if nameField, ok := users.Fields.GetByName("name").(*core.TextField); ok && nameField != nil {
		nameField.Required = true
		nameField.Max = 255
	} else {
		users.Fields.Add(&core.TextField{
			Name:     "name",
			Required: true,
			Max:      255,
		})
	}

	if users.Fields.GetByName("active") == nil {
		users.Fields.Add(&core.BoolField{Name: "active"})
	}
	if users.Fields.GetByName("site_admin") == nil {
		users.Fields.Add(&core.BoolField{Name: "site_admin"})
	}
	if users.Fields.GetByName("locale") == nil {
		users.Fields.Add(&core.SelectField{
			Name:      "locale",
			Values:    supportedLocales,
			MaxSelect: 1,
		})
	}
	if users.Fields.GetByName("disabled_at") == nil {
		users.Fields.Add(&core.DateField{Name: "disabled_at"})
	}
	if users.Fields.GetByName("disabled_reason") == nil {
		users.Fields.Add(&core.TextField{
			Name: "disabled_reason",
			Max:  500,
		})
	}
	if users.Fields.GetByName("created") == nil {
		users.Fields.Add(&core.AutodateField{
			Name:     "created",
			OnCreate: true,
		})
	}
	if users.Fields.GetByName("updated") == nil {
		users.Fields.Add(&core.AutodateField{
			Name:     "updated",
			OnCreate: true,
			OnUpdate: true,
		})
	}

	users.Fields.RemoveByName("avatar")
	users.OAuth2.MappedFields.AvatarURL = ""
	users.Fields.GetByName(core.FieldNamePassword).(*core.PasswordField).Min = 12

	// Enforce case-insensitive email uniqueness and lookup via COLLATE NOCASE.
	replaceEmailUniqueIndexNocase(users, "idx_users_email_nocase")

	// Auth policy (plan items 11 & 12):
	// - Verified, active, non-disabled staff only.
	// - Password + email OTP with unconditional MFA and 5-minute windows.
	// - OAuth2 disabled.
	// - 8-hour auth tokens, 5-minute file tokens.
	users.AuthRule = types.Pointer("verified = true && active = true && disabled_at = ''")
	users.ManageRule = nil

	users.PasswordAuth.Enabled = true
	users.PasswordAuth.IdentityFields = []string{core.FieldNameEmail}

	users.OAuth2.Enabled = false
	users.OAuth2.Providers = nil

	users.OTP.Enabled = true
	users.OTP.Duration = challengeDurationSeconds
	users.OTP.Length = otpLength
	users.OTP.EmailTemplate = core.EmailTemplate{
		Subject: "Your " + core.EmailPlaceholderAppName + " sign-in code",
		Body: `<p>Hello,</p>
<p>Use the one-time verification code below to complete your ` + core.EmailPlaceholderAppName + ` sign-in. This code expires in 5 minutes.</p>
<p><strong>` + core.EmailPlaceholderOTP + `</strong></p>
<p>If you did not request this code, ignore this email and change your password.</p>`,
	}

	users.MFA.Enabled = true
	users.MFA.Duration = challengeDurationSeconds
	users.MFA.Rule = "" // unconditional for all staff

	users.AuthToken.Duration = staffTokenDurationSeconds
	users.FileToken.Duration = fileTokenDurationSeconds
	users.PasswordResetToken.Duration = resetTokenDurationSeconds
	users.EmailChangeToken.Duration = emailChangeDurationSeconds
	users.VerificationToken.Duration = verifyTokenDurationSeconds

	users.AuthAlert.Enabled = true
	users.AuthAlert.EmailTemplate = core.EmailTemplate{
		Subject: "New sign-in to your " + core.EmailPlaceholderAppName + " account",
		Body: `<p>Hello,</p>
<p>We noticed a sign-in to your ` + core.EmailPlaceholderAppName + ` account from a new device or location:</p>
<p><em>` + core.EmailPlaceholderAlertInfo + `</em></p>
<p>If this was not you, reset your password immediately to revoke active sessions.</p>`,
	}

	users.VerificationTemplate = core.EmailTemplate{
		Subject: "Verify your " + core.EmailPlaceholderAppName + " email address",
		Body: `<p>Hello,</p>
<p>Confirm your email address to activate your ` + core.EmailPlaceholderAppName + ` account:</p>
<p><a class="btn" href="` + core.EmailPlaceholderAppURL + `/auth/confirm-verification#token=` + core.EmailPlaceholderToken + `" target="_blank" rel="noopener">Verify email</a></p>
<p>If you did not create this account, you can safely ignore this email.</p>`,
	}
	users.ResetPasswordTemplate = core.EmailTemplate{
		Subject: "Reset your " + core.EmailPlaceholderAppName + " password",
		Body: `<p>Hello,</p>
<p>Use the link below to choose a new password for your ` + core.EmailPlaceholderAppName + ` account:</p>
<p><a class="btn" href="` + core.EmailPlaceholderAppURL + `/auth/confirm-password-reset#token=` + core.EmailPlaceholderToken + `" target="_blank" rel="noopener">Reset password</a></p>
<p>If you did not ask to reset your password, you can safely ignore this email.</p>`,
	}
	users.ConfirmEmailChangeTemplate = core.EmailTemplate{
		Subject: "Confirm your new " + core.EmailPlaceholderAppName + " email address",
		Body: `<p>Hello,</p>
<p>Use the link below to confirm your new email address:</p>
<p><a class="btn" href="` + core.EmailPlaceholderAppURL + `/auth/confirm-email-change#token=` + core.EmailPlaceholderToken + `" target="_blank" rel="noopener">Confirm new email</a></p>
<p>If you did not request this change, ignore this email and review your security settings.</p>`,
	}

	// API rules:
	// - Self list/view only for verified, active, non-disabled staff records.
	// - Public create closed by default via site_settings (registrations_enabled)
	//   and rejects client-supplied server-controlled fields.
	// - Native update, delete, and manage rules remain locked (nil).
	selfStaffRule := "id = @request.auth.id && @request.auth.collectionName = 'users' && @request.auth.verified = true && @request.auth.active = true && @request.auth.disabled_at = ''"
	users.ListRule = types.Pointer(selfStaffRule)
	users.ViewRule = types.Pointer(selfStaffRule)
	users.CreateRule = types.Pointer(
		"@request.auth.id = '' && " +
			"@collection.site_settings.key ?= 'registrations_enabled' && " +
			"@collection.site_settings.enabled ?= true && " +
			"@request.body.site_admin:isset = false && " +
			"@request.body.active:isset = false && " +
			"@request.body.verified:isset = false && " +
			"@request.body.disabled_at:isset = false && " +
			"@request.body.disabled_reason:isset = false",
	)
	users.UpdateRule = nil
	users.DeleteRule = nil

	return txApp.Save(users)
}

func createPortalAuthCollection(txApp core.App, name string) error {
	col := core.NewAuthCollection(name)

	col.Fields.Add(
		&core.TextField{
			Name: "name",
			Max:  255,
		},
		&core.BoolField{
			Name: "active",
		},
		&core.BoolField{
			Name: "has_active_link",
		},
		&core.SelectField{
			Name:      "locale",
			Values:    supportedLocales,
			MaxSelect: 1,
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

	replaceEmailUniqueIndexNocase(col, "idx_"+name+"_email_nocase")

	// Portal collections are strictly OTP-only, server-provisioned, and require
	// an active linked contact (verified in both AuthRule and live request hooks).
	col.AuthRule = types.Pointer("verified = true && active = true && has_active_link = true")
	col.ManageRule = nil

	col.PasswordAuth.Enabled = false
	col.PasswordAuth.IdentityFields = nil
	col.OAuth2.Enabled = false
	col.OAuth2.Providers = nil

	col.OTP.Enabled = true
	col.OTP.Duration = challengeDurationSeconds
	col.OTP.Length = otpLength
	col.OTP.EmailTemplate = core.EmailTemplate{
		Subject: "Your " + core.EmailPlaceholderAppName + " portal sign-in code",
		Body: `<p>Hello,</p>
<p>Use the one-time code below to sign in to ` + core.EmailPlaceholderAppName + `. This code expires in 5 minutes.</p>
<p><strong>` + core.EmailPlaceholderOTP + `</strong></p>
<p>If you did not request this code, you can safely ignore this email.</p>`,
	}

	col.MFA.Enabled = false
	col.AuthToken.Duration = portalTokenDurationSeconds
	col.FileToken.Duration = fileTokenDurationSeconds
	col.VerificationToken.Duration = verifyTokenDurationSeconds
	col.AuthAlert.Enabled = false

	col.VerificationTemplate = core.EmailTemplate{
		Subject: core.EmailPlaceholderAppName + " portal access",
		Body:    `<p>Open the portal link provided by your organization and request a one-time sign-in code.</p>`,
	}
	col.ResetPasswordTemplate = col.VerificationTemplate
	col.ConfirmEmailChangeTemplate = core.EmailTemplate{
		Subject: core.EmailPlaceholderAppName + " portal email update",
		Body:    `<p>Portal email changes are managed by the organization administrator.</p>`,
	}

	// Self list/view only when live portal auth record is verified, active, and linked.
	// Create, update, delete, and manage stay locked (server-controlled).
	selfPortalRule := fmt.Sprintf(
		"id = @request.auth.id && @request.auth.collectionName = '%s' && @request.auth.verified = true && @request.auth.active = true && @request.auth.has_active_link = true",
		name,
	)
	col.ListRule = types.Pointer(selfPortalRule)
	col.ViewRule = types.Pointer(selfPortalRule)
	col.CreateRule = nil
	col.UpdateRule = nil
	col.DeleteRule = nil

	return txApp.Save(col)
}

func replaceEmailUniqueIndexNocase(col *core.Collection, indexName string) {
	filtered := make(types.JSONArray[string], 0, len(col.Indexes)+1)
	for _, raw := range col.Indexes {
		parsed := dbutils.ParseIndex(raw)
		if parsed.Unique && len(parsed.Columns) == 1 && strings.EqualFold(parsed.Columns[0].Name, core.FieldNameEmail) {
			continue
		}
		filtered = append(filtered, raw)
	}
	col.Indexes = filtered
	col.AddIndex(indexName, true, "`email` COLLATE NOCASE", "`email` != ''")
}
