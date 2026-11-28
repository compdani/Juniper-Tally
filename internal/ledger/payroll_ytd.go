package ledger

import (
	"crypto/sha256"
	"fmt"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/payroll"
)

type PayrollYTDAmounts = payroll.YearToDate

func payrollOpeningFields(a *PayrollYTDAmounts) []struct {
	name  string
	value *int64
} {
	return []struct {
		name  string
		value *int64
	}{
		{"gross_cents", &a.GrossCents},
		{"tax_withheld_cents", &a.TaxWithheldCents},
		{"employee_deductions_cents", &a.EmployeeDeductionsCents},
		{"net_pay_cents", &a.NetPayCents},
		{"employer_contributions_cents", &a.EmployerContributionsCents},
	}
}

const payrollYTDRunFilter = `i.company = {:company} AND i.contact = {:contact} AND r.id != {:run}
		  AND r.pay_date BETWEEN {:year_start} AND {:year_end}
		  AND (r.status IN ('posted', 'paid') OR
		       (r.status = 'calculated' AND (r.pay_date < {:date} OR
		        (r.pay_date = {:date} AND r.public_id < {:public_id}))))`

type payrollYTDBasis struct {
	PayrollYTDAmounts
	EarlierCalculated int    `db:"earlier_calculated"`
	RecurringHistory  string `db:"recurring_history"`
}

func (y payrollYTDBasis) fingerprint() string {
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Append(nil, y.PayrollYTDAmounts, y.RecurringHistory)))
}

// payrollYTD counts all posted runs in the year, including backdated corrections,
// and calculated runs ordered before this one by pay date and public ID.
func payrollYTD(app core.App, run, profile *core.Record) (payrollYTDBasis, error) {
	date := run.GetString("pay_date")
	year := date[:4]
	var y payrollYTDBasis
	err := app.DB().NewQuery(`
		SELECT
			COALESCE(SUM(i.gross_cents), 0) AS gross_cents,
			COALESCE(SUM(i.tax_withheld_cents), 0) AS tax_withheld_cents,
			COALESCE(SUM(i.employee_deductions_cents), 0) AS employee_deductions_cents,
			COALESCE(SUM(i.net_pay_cents), 0) AS net_pay_cents,
			COALESCE(SUM(i.employer_contributions_cents), 0) AS employer_contributions_cents,
			COALESCE(SUM(r.status = 'calculated'), 0) AS earlier_calculated,
			COALESCE(GROUP_CONCAT(i.recurring_deductions || '/' || i.recurring_contributions, char(10)
				ORDER BY r.pay_date, r.public_id), '') AS recurring_history
		FROM pay_run_items i
		JOIN pay_runs r ON r.id = i.pay_run AND r.company = i.company
		WHERE ` + payrollYTDRunFilter).Bind(payrollYTDParams(run, profile)).One(&y)
	if err != nil {
		return payrollYTDBasis{}, err
	}
	if stringsDateYear(profile.GetString("opening_balances_as_of")) == year {
		for _, field := range payrollOpeningFields(&y.PayrollYTDAmounts) {
			*field.value += profile.GetInt64("opening_" + field.name)
		}
	}
	return y, nil
}

func payrollYTDParams(run, profile *core.Record) dbx.Params {
	date := run.GetString("pay_date")
	year := date[:4]
	return dbx.Params{
		"company": run.GetString("company"), "contact": profile.GetString("contact"), "run": run.Id,
		"year_start": year + "-01-01", "year_end": year + "-12-31", "date": date, "public_id": run.GetInt64("public_id"),
	}
}

func stringsDateYear(date string) string {
	if len(date) != 10 {
		return ""
	}
	return date[:4]
}

func payrollRunItems(app core.App, run *core.Record) ([]*core.Record, error) {
	return app.FindRecordsByFilter(CollectionPayRunItems, "company = {:company} && pay_run = {:run}", "public_id", 0, 0,
		dbx.Params{"company": run.GetString("company"), "run": run.Id})
}

func payrollProfileForItem(app core.App, item *core.Record) (*core.Record, error) {
	return app.FindFirstRecordByFilter(CollectionEmployeePayrollProfiles, "company = {:company} && contact = {:contact}",
		dbx.Params{"company": item.GetString("company"), "contact": item.GetString("contact")})
}

func assertPayrollYTD(app core.App, run, item *core.Record) error {
	profile, err := payrollProfileForItem(app, item)
	if err != nil {
		return err
	}
	basis, err := payrollYTD(app, run, profile)
	if err != nil {
		return err
	}
	if basis.EarlierCalculated > 0 {
		return fmt.Errorf("%w: post the employee's earlier calculated run first", ErrDocumentConflict)
	}
	if item.GetString("ytd_basis_hash") != basis.fingerprint() {
		return fmt.Errorf("%w: payroll year-to-date changed, recalculate the run", ErrDocumentConflict)
	}
	return nil
}

func payrollAccountInTx(app core.App, companyID string, id int64, code string) (*core.Record, error) {
	var account *core.Record
	var err error
	if id > 0 {
		account, err = findCompanyAccount(app, companyID, id)
	} else {
		account, err = app.FindFirstRecordByFilter(CollectionAccounts, "company = {:company} && code = {:code}",
			dbx.Params{"company": companyID, "code": code})
	}
	if err != nil || accountDeleted(account) || !account.GetBool("is_active") {
		return nil, fmt.Errorf("%w: active payroll account %s is required", ErrInvalidDocument, code)
	}
	return account, nil
}
