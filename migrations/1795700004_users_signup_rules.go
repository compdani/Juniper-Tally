package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

const usersSignupRuleBase = "@request.auth.id = '' && " +
	"@collection.site_settings.key ?= 'registrations_enabled' && " +
	"@collection.site_settings.enabled ?= true && " +
	"@request.body.site_admin:isset = false && " +
	"@request.body.active:isset = false && " +
	"@request.body.verified:isset = false && " +
	"@request.body.disabled_at:isset = false && " +
	"@request.body.disabled_reason:isset = false"

// usersSignupRule matches access.ruleUsersCreate: public staff signup may not
// set a current company, a two-factor enrollment, the disabling actor or the
// record id.
const usersSignupRule = usersSignupRuleBase + " && " +
	"@request.body.current_company:isset = false && " +
	"@request.body.two_factor_enrolled_at:isset = false && " +
	"@request.body.disabled_by:isset = false && " +
	"@request.body.id:isset = false"

func init() {
	m.Register(func(app core.App) error {
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		rule := usersSignupRule
		users.CreateRule = &rule
		return app.Save(users)
	}, func(app core.App) error {
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		rule := usersSignupRuleBase
		users.CreateRule = &rule
		return app.Save(users)
	})
}
