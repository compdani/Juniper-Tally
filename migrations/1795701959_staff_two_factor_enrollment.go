package migrations

import (
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

// 1795701959 records when a staff account completed the native password +
// emailed-OTP sign-in. Laravel stores its TOTP confirmation on users
// (two_factor_confirmed_at); the port's native second factor is the emailed
// code, so the first completed OTP sign-in is the enrollment moment that
// companies.require_two_factor checks for owners and admins.
func init() {
	m.Register(func(app core.App) error {
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		if users.Fields.GetByName("two_factor_enrolled_at") == nil {
			users.Fields.Add(&core.DateField{Name: "two_factor_enrolled_at"})
			if err := app.Save(users); err != nil {
				return err
			}
			// Existing staff accounts already sign in with password + emailed
			// code, so they are enrolled; new accounts enroll on first sign-in.
			if _, err := app.DB().NewQuery(`UPDATE users SET two_factor_enrolled_at = {:now} WHERE two_factor_enrolled_at = '' OR two_factor_enrolled_at IS NULL`).
				Bind(dbx.Params{"now": time.Now().UTC().Format(types.DefaultDateLayout)}).Execute(); err != nil {
				return err
			}
		}
		return nil
	}, func(app core.App) error {
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		users.Fields.RemoveByName("two_factor_enrolled_at")
		return app.Save(users)
	})
}
