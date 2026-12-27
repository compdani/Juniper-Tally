package ledger

import (
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
)

// Pay run and payroll check entries name employees and state their pay. People
// without payroll access, and API keys and integrations, see HiddenPayrollMemo
// and one total per account instead. Reversals carry the source kind of the
// entry they void, so one test covers both.
const (
	payRunSourceKind        = "pay_run"
	payrollChequeSourceKind = "payroll_cheque"

	// PayrollSourceKindsSQL is the IN list of a journal entry's source_kind.
	PayrollSourceKindsSQL = "('" + payRunSourceKind + "', '" + payrollChequeSourceKind + "')"
	HiddenPayrollMemo     = "Payroll"
)

func IsPayrollSource(kind string) bool {
	return kind == payRunSourceKind || kind == payrollChequeSourceKind
}

// HidesPayroll reports whether payroll details must be masked for actor.
func HidesPayroll(actor *access.Principal) bool {
	return actor == nil || !actor.CanAccessSection(auth.SectionPayroll)
}
