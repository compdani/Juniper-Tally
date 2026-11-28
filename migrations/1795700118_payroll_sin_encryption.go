package migrations

import (
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
	"github.com/compdani/lineledger/internal/payroll"
)

func init() {
	m.Register(func(app core.App) error {
		profiles, err := app.FindCollectionByNameOrId("employee_payroll_profiles")
		if err != nil {
			return err
		}
		records, err := app.FindRecordsByFilter(profiles.Name, "sin_encrypted != ''", "", 0, 0)
		if err != nil {
			return err
		}
		for _, profile := range records {
			sealed := profile.GetString("sin_encrypted")
			if strings.HasPrefix(sealed, "v2:") {
				continue
			}
			upgraded, err := payroll.UpgradeLegacySIN(app.EncryptionEnv(), profile.GetString("company"), profile.GetString("contact"), sealed)
			if err != nil {
				return err
			}
			profile.Set("sin_encrypted", upgraded)
			if err := app.Save(profile); err != nil {
				return err
			}
		}
		profiles.Fields.GetByName("sin_encrypted").(*core.TextField).Hidden = true
		return app.Save(profiles)
	}, func(app core.App) error {
		// Keep the stronger ciphertext when rolling back schema changes.
		return nil
	})
}
