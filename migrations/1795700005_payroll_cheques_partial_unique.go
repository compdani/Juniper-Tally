package migrations

import (
	"slices"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

const (
	payrollChequesRunItemIndex   = "idx_payroll_cheques_run_item"
	payrollChequesRunItemFull    = "CREATE UNIQUE INDEX `idx_payroll_cheques_run_item` ON `payroll_cheques` (pay_run_item)"
	payrollChequesRunItemPartial = "CREATE UNIQUE INDEX `idx_payroll_cheques_run_item` ON `payroll_cheques` (pay_run_item) WHERE status != 'voided'"
)

// A voided payroll cheque no longer pays its pay-run item, so only one live
// (non-voided) cheque per item is unique. The replacement cheque can then be
// issued and the pay run can reach "paid" again.
func init() {
	m.Register(func(app core.App) error {
		return setPayrollChequeRunItemIndex(app, payrollChequesRunItemPartial)
	}, func(app core.App) error {
		return setPayrollChequeRunItemIndex(app, payrollChequesRunItemFull)
	})
}

func setPayrollChequeRunItemIndex(app core.App, index string) error {
	cheques, err := app.FindCollectionByNameOrId("payroll_cheques")
	if err != nil {
		return err
	}
	cheques.Indexes = slices.DeleteFunc(cheques.Indexes, func(existing string) bool {
		return strings.Contains(existing, "`"+payrollChequesRunItemIndex+"`")
	})
	cheques.Indexes = append(cheques.Indexes, index)
	return app.Save(cheques)
}
