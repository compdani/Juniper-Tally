package migrations

import (
	"fmt"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

// Keep these versions fixed for the historical migration.
const originalLegalVersion = "2026-07-28"
const forkLegalVersion = "2026-11-26"

func init() {
	m.Register(func(txApp core.App) error {
		return updateForkLegalRules(txApp, forkLegalVersion)
	}, func(txApp core.App) error {
		return updateForkLegalRules(txApp, originalLegalVersion)
	})
}

func updateForkLegalRules(txApp core.App, version string) error {
	// Use the rules introduced in migration 0004, changing only the accepted version.
	withVersion := func(rule string) *string {
		return types.Pointer(strings.ReplaceAll(rule, "'"+originalLegalVersion+"'", "'"+version+"'"))
	}
	prefs, err := txApp.FindCollectionByNameOrId("user_preferences")
	if err != nil {
		return fmt.Errorf("find user preferences: %w", err)
	}
	prefs.ListRule = withVersion(userPreferencesReadDeleteRule)
	prefs.ViewRule = withVersion(userPreferencesReadDeleteRule)
	prefs.CreateRule = withVersion(userPreferencesCreateRule)
	prefs.UpdateRule = withVersion(userPreferencesUpdateRule)
	prefs.DeleteRule = withVersion(userPreferencesReadDeleteRule)
	if err := txApp.Save(prefs); err != nil {
		return fmt.Errorf("update legal requirements on user preferences: %w", err)
	}
	nav, err := txApp.FindCollectionByNameOrId(CompanyNavSummariesCollection)
	if err != nil {
		return fmt.Errorf("find company navigation view: %w", err)
	}
	nav.ListRule = withVersion(companyNavSummariesReadRule)
	nav.ViewRule = withVersion(companyNavSummariesReadRule)
	if err := txApp.Save(nav); err != nil {
		return fmt.Errorf("update legal requirements on company navigation: %w", err)
	}
	return nil
}
