package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// companySettingsField stores Laravel's companies.settings JSON document.
// New companies write the onboarding block and the setup answers there; the
// accounting basis lives under accounting_basis.
const companySettingsField = "settings"

// addedCompanyEditLockResource keeps the company settings editor on the same
// staff lease as the other settings forms. Order matches
// internal/editlock.SupportedResources after its append.
var addedCompanyEditLockResource = "companies"

func init() {
	m.Register(func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		if companies.Fields.GetByName(companySettingsField) == nil {
			companies.Fields.Add(&core.JSONField{Name: companySettingsField, MaxSize: 262144})
			if err := txApp.Save(companies); err != nil {
				return err
			}
		}

		current, err := editLockResourceValues(txApp)
		if err != nil {
			return err
		}
		if !slices.Contains(current, addedCompanyEditLockResource) {
			current = append(slices.Clone(current), addedCompanyEditLockResource)
			return setEditLockResources(txApp, current)
		}
		return nil
	}, func(txApp core.App) error {
		current, err := editLockResourceValues(txApp)
		if err != nil {
			return err
		}
		if err := deleteEditLocksForResource(txApp, addedCompanyEditLockResource); err != nil {
			return err
		}
		next := slices.DeleteFunc(slices.Clone(current), func(value string) bool {
			return value == addedCompanyEditLockResource
		})
		if err := setEditLockResources(txApp, next); err != nil {
			return err
		}

		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		if companies.Fields.GetByName(companySettingsField) != nil {
			companies.Fields.RemoveByName(companySettingsField)
			if err := txApp.Save(companies); err != nil {
				return err
			}
		}
		return nil
	})
}
