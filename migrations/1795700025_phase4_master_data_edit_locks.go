package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// phase4MasterDataEditLockResources is the edit_locks select after this
// migration. Keep the order aligned with internal/editlock.SupportedResources.
var phase4MasterDataEditLockResources = []string{
	"accounts",
	"journal_entries",
	"asset_categories",
	"payment_terms",
	"payment_methods",
	"tax_agencies",
	"tax_codes",
}

// phase4MasterDataEditLockPriorResources is the select restored by Down. It is
// the value migration 0017 left behind.
var phase4MasterDataEditLockPriorResources = []string{
	"accounts",
	"journal_entries",
	"asset_categories",
}

func init() {
	m.Register(func(txApp core.App) error {
		// Widening the select leaves every existing account, journal, and asset
		// category lease row in place.
		return setEditLockResources(txApp, phase4MasterDataEditLockResources)
	}, func(txApp core.App) error {
		// Master-data leases cannot remain once the select no longer allows
		// them. Account, journal, and asset category leases are left untouched.
		for _, resource := range []string{
			"payment_terms",
			"payment_methods",
			"tax_agencies",
			"tax_codes",
		} {
			if err := deleteEditLocksForResource(txApp, resource); err != nil {
				return err
			}
		}
		return setEditLockResources(txApp, phase4MasterDataEditLockPriorResources)
	})
}
