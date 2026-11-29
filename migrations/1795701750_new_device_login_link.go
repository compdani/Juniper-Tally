package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Update the PocketBase new-device alert to Laravel's copy and give it the
// security-settings action link. The subject already matched; this adds the
// link the Laravel notification carries.
func init() {
	m.Register(func(txApp core.App) error {
		users, err := txApp.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		users.AuthAlert.EmailTemplate = core.EmailTemplate{
			Subject: "New sign-in to your " + core.EmailPlaceholderAppName + " account",
			Body: `<p>Hello,</p>
<p>We noticed a sign-in to your ` + core.EmailPlaceholderAppName + ` account from a new device or location:</p>
<p><em>` + core.EmailPlaceholderAlertInfo + `</em></p>
<p>If this was not you, change your password now and review your account security.</p>
<p><a class="btn" href="` + core.EmailPlaceholderAppURL + `/settings/security" target="_blank" rel="noopener">Review security settings</a></p>`,
		}
		return txApp.Save(users)
	}, func(txApp core.App) error {
		users, err := txApp.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		users.AuthAlert.EmailTemplate = core.EmailTemplate{
			Subject: "New sign-in to your LineLedger account",
			Body: `<p>Hello,</p>
<p>We noticed a sign-in to your LineLedger account from a new device or location:</p>
<p><em>` + core.EmailPlaceholderAlertInfo + `</em></p>
<p>If this was not you, reset your password immediately to revoke active sessions.</p>`,
		}
		return txApp.Save(users)
	})
}
