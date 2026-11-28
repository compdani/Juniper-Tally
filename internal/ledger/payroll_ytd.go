package ledger

import (
	"crypto/sha256"
	"fmt"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/payroll"
)

type PayrollYTDAmounts struct {
	Pensionable   Cents `db:"pensionable_cents" json:"pensionable_cents"`
	Insurable     Cents `db:"insurable_cents" json:"insurable_cents"`
	QPIPInsurable Cents `db:"qpip_insurable_cents" json:"qpip_insurable_cents"`
	CPP           Cents `db:"cpp_cents" json:"cpp_cents"`
	CPP2          Cents `db:"cpp2_cents" json:"cpp2_cents"`
	QPP           Cents `db:"qpp_cents" json:"qpp_cents"`
	QPP2          Cents `db:"qpp2_cents" json:"qpp2_cents"`
	EI            Cents `db:"ei_cents" json:"ei_cents"`
	QPIP          Cents `db:"qpip_cents" json:"qpip_cents"`
}

func (a *PayrollYTDAmounts) fields() []struct {
	name  string
	value *Cents
} {
	return []struct {
		name  string
		value *Cents
	}{
		{"pensionable_cents", &a.Pensionable}, {"insurable_cents", &a.Insurable},
		{"qpip_insurable_cents", &a.QPIPInsurable}, {"cpp_cents", &a.CPP},
		{"cpp2_cents", &a.CPP2}, {"qpp_cents", &a.QPP}, {"qpp2_cents", &a.QPP2},
		{"ei_cents", &a.EI}, {"qpip_cents", &a.QPIP},
	}
}

type payrollYTDBasis struct {
	PayrollYTDAmounts
	EarlierCalculated int   `db:"earlier_calculated"`
	BonusTaxableCents int64 `db:"bonus_taxable_cents"`
}

func (y payrollYTDBasis) fingerprint() string {
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Append(nil, y.PayrollYTDAmounts, y.BonusTaxableCents)))
}

// payrollYTD counts all posted runs in the year, including backdated corrections,
// and calculated runs ordered before this one by pay date and public ID.
func payrollYTD(app core.App, run, profile *core.Record) (payrollYTDBasis, error) {
	date := run.GetString("pay_date")
	year := date[:4]
	var y payrollYTDBasis
	err := app.DB().NewQuery(`
		SELECT
			COALESCE(SUM(CASE WHEN i.ytd_basis_hash = '' THEN i.gross_cents ELSE i.pensionable_cents END), 0) AS pensionable_cents,
			COALESCE(SUM(CASE WHEN i.ytd_basis_hash = '' THEN i.gross_cents ELSE i.insurable_cents END), 0) AS insurable_cents,
			COALESCE(SUM(CASE WHEN i.ytd_basis_hash = '' AND i.province = 'QC' THEN i.gross_cents ELSE i.qpip_insurable_cents END), 0) AS qpip_insurable_cents,
			COALESCE(SUM(i.cpp_cents), 0) AS cpp_cents,
			COALESCE(SUM(i.cpp2_cents), 0) AS cpp2_cents,
			COALESCE(SUM(i.qpp_cents), 0) AS qpp_cents,
			COALESCE(SUM(i.qpp2_cents), 0) AS qpp2_cents,
			COALESCE(SUM(i.ei_cents), 0) AS ei_cents,
			COALESCE(SUM(i.qpip_cents), 0) AS qpip_cents,
			COALESCE(SUM(i.bonus_taxable_cents), 0) AS bonus_taxable_cents,
			COALESCE(SUM(r.status = 'calculated'), 0) AS earlier_calculated
		FROM pay_run_items i
		JOIN pay_runs r ON r.id = i.pay_run AND r.company = i.company
		WHERE i.company = {:company} AND i.contact = {:contact} AND r.id != {:run}
		  AND r.pay_date BETWEEN {:year_start} AND {:year_end}
		  AND (r.status IN ('posted', 'paid') OR
		       (r.status = 'calculated' AND (r.pay_date < {:date} OR
		        (r.pay_date = {:date} AND r.public_id < {:public_id}))))
	`).Bind(dbx.Params{
		"company": run.GetString("company"), "contact": profile.GetString("contact"), "run": run.Id,
		"year_start": year + "-01-01", "year_end": year + "-12-31", "date": date, "public_id": run.GetInt64("public_id"),
	}).One(&y)
	if err != nil {
		return payrollYTDBasis{}, err
	}
	if stringsDateYear(profile.GetString("opening_balances_as_of")) == year {
		for _, field := range y.fields() {
			*field.value += Cents(profile.GetInt64("opening_" + field.name))
		}
	}
	return y, nil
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

func assertPayrollYTD(app core.App, run, item *core.Record, date DateOnly) error {
	constants, err := payroll.ConstantsFor(string(date), item.GetString("province"))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidDocument, err)
	}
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
	pension, pension2, ei, qpip := constants.EmployeeContributionLimits()
	type contributionLimit struct {
		field   string
		prior   Cents
		maximum int64
	}
	limits := []contributionLimit{{"ei_cents", basis.EI, ei}}
	if constants.IsQuebec() {
		limits = append(limits,
			contributionLimit{"qpp_cents", basis.QPP, pension},
			contributionLimit{"qpp2_cents", basis.QPP2, pension2},
			contributionLimit{"qpip_cents", basis.QPIP, qpip},
		)
	} else {
		limits = append(limits,
			contributionLimit{"cpp_cents", basis.CPP, pension},
			contributionLimit{"cpp2_cents", basis.CPP2, pension2},
		)
	}
	for _, limit := range limits {
		if amount := item.GetInt64(limit.field); amount > 0 && amount+int64(limit.prior) > limit.maximum {
			return fmt.Errorf("%w: %s exceeds the employee's annual maximum", ErrDocumentConflict, limit.field)
		}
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
