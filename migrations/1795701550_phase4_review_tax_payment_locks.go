package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// phase4ReviewTaxPaymentEditLockResources extends edit_locks.resource with the
// For Review statement-import lease and the tax-payment lease. Keep the order
// aligned with the tail of internal/editlock.SupportedResources.
var phase4ReviewTaxPaymentEditLockResources = []string{"bank_statement_imports", "tax_return_payments"}

func init() {
	m.Register(func(txApp core.App) error {
		return appendEditLockResources(txApp, phase4ReviewTaxPaymentEditLockResources)
	}, func(txApp core.App) error {
		for _, resource := range phase4ReviewTaxPaymentEditLockResources {
			if err := deleteEditLocksForResource(txApp, resource); err != nil {
				return err
			}
		}
		return dropEditLockResources(txApp, phase4ReviewTaxPaymentEditLockResources)
	})
}
