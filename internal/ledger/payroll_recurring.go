package ledger

import (
	"context"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/payroll"
)

const payrollRecurringCollection = "employee_recurring_items"

type PayrollRecurringItem struct {
	Kind               string `json:"kind"`
	Code               string `json:"code"`
	Name               string `json:"name"`
	Type               string `json:"type,omitempty"`
	CalcType           string `json:"calc_type,omitempty"`
	CalcBasis          string `json:"calc_basis,omitempty"`
	AmountCents        Cents  `json:"amount_cents"`
	PercentBP          int64  `json:"percent_bp"`
	AnnualMaximumCents *Cents `json:"annual_maximum_cents"`
	Pensionable        *bool  `json:"cpp_qpp"`
	Insurable          *bool  `json:"ei_insurable_earnings"`
	QPIPInsurable      *bool  `json:"qpip"`
	TaxableFederal     *bool  `json:"taxable_federal"`
	TaxableProvincial  *bool  `json:"taxable_provincial"`
	PreTaxFederal      *bool  `json:"pre_tax_federal"`
	PreTaxProvincial   *bool  `json:"pre_tax_provincial"`
	BonusMethod        *bool  `json:"tax_as_bonus"`
	NetPayOnly         *bool  `json:"add_to_net_pay_only"`
	BasesOnly          bool   `json:"add_to_bases_only"`
	SubtractFromSalary bool   `json:"subtract_from_salary"`
	ExpenseAccountID   int64  `json:"expense_account_id,omitempty"`
	LiabilityAccountID int64  `json:"liability_account_id,omitempty"`
	T4Box              string `json:"t4_box,omitempty"`
	Active             bool   `json:"active"`
}

type PayrollRecurringAmount struct {
	Code               string `json:"code"`
	Name               string `json:"name"`
	AmountCents        Cents  `json:"amount_cents"`
	ExpenseAccountID   int64  `json:"expense_account_id,omitempty"`
	LiabilityAccountID int64  `json:"liability_account_id,omitempty"`
	ReducesTaxable     bool   `json:"reduces_taxable,omitempty"`
	T4Box              string `json:"t4_box,omitempty"`
}

type payrollRecurringCalculation struct {
	Earnings      []PayrollManualEarning
	Deductions    []PayrollRecurringAmount
	Contributions []PayrollRecurringAmount
	PreTax        int64
	Voluntary     int64
	EmployerCost  int64
}

var payrollRecurringCode = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)
var payrollT4Box = regexp.MustCompile(`^[0-9]{2}$`)

func normalizePayrollRecurringItem(item *PayrollRecurringItem) error {
	item.Code = strings.ToLower(strings.TrimSpace(item.Code))
	item.Name = strings.TrimSpace(item.Name)
	if !payrollRecurringCode.MatchString(item.Code) || item.Name == "" || len([]rune(item.Name)) > 255 ||
		item.AmountCents < 0 || item.PercentBP < 0 || item.PercentBP > 100000 ||
		(item.AnnualMaximumCents != nil && *item.AnnualMaximumCents < 0) ||
		item.ExpenseAccountID < 0 || item.LiabilityAccountID < 0 ||
		(item.T4Box != "" && !payrollT4Box.MatchString(item.T4Box)) {
		return fmt.Errorf("%w: invalid payroll recurring item", ErrInvalidDocument)
	}
	switch item.Kind {
	case "earning", "deduction", "contribution":
		if item.CalcType == "" {
			item.CalcType = "fixed"
		}
		if item.CalcType != "fixed" && item.CalcType != "percent_of_gross" {
			return fmt.Errorf("%w: invalid payroll recurring calculation type", ErrInvalidDocument)
		}
	case "accrual":
		switch item.CalcBasis {
		case "hours", "dollars", "units", "miles", "percent_of_earnings", "cents_per_hour", "percent_of_hours":
		default:
			return fmt.Errorf("%w: invalid payroll accrual basis", ErrInvalidDocument)
		}
	default:
		return fmt.Errorf("%w: invalid payroll recurring item category", ErrInvalidDocument)
	}
	return nil
}

func (s *Service) PayrollRecurringItems(ctx context.Context, actor *access.Principal, companyID string, contactID int64) ([]PayrollRecurringItem, error) {
	var items []PayrollRecurringItem
	err := s.app.RunInTransaction(func(app core.App) error {
		if _, err := s.authorizer.AuthorizeInTx(app, actor, companyID, payrollFilingReadOptions); err != nil {
			return err
		}
		profile, err := payrollRecurringProfile(app, companyID, contactID)
		if err != nil {
			return err
		}
		items, err = payrollRecurringItemsForProfile(app, profile, false)
		return err
	})
	return items, err
}

func (s *Service) SetPayrollRecurringItems(ctx context.Context, actor *access.Principal, companyID string, contactID int64, items []PayrollRecurringItem) error {
	seen := make(map[string]bool, len(items))
	for i := range items {
		if err := normalizePayrollRecurringItem(&items[i]); err != nil {
			return err
		}
		key := items[i].Kind + "/" + items[i].Code
		if seen[key] {
			return fmt.Errorf("%w: duplicate payroll recurring item code", ErrInvalidDocument)
		}
		seen[key] = true
	}
	return s.app.RunInTransaction(func(app core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(app, actor, companyID, payrollAuthOptions)
		if err != nil {
			return err
		}
		profile, err := payrollRecurringProfile(app, companyID, contactID)
		if err != nil {
			return err
		}
		existing, err := app.FindRecordsByFilter(payrollRecurringCollection, "company = {:company} && profile = {:profile}", "", 0, 0,
			dbx.Params{"company": companyID, "profile": profile.Id})
		if err != nil {
			return err
		}
		for _, record := range existing {
			if err := app.Delete(record); err != nil {
				return err
			}
		}
		col, err := app.FindCollectionByNameOrId(payrollRecurringCollection)
		if err != nil {
			return err
		}
		for _, item := range items {
			for _, id := range []int64{item.ExpenseAccountID, item.LiabilityAccountID} {
				if id > 0 {
					if _, err := payrollAccountInTx(app, companyID, id, ""); err != nil {
						return err
					}
				}
			}
			rec := core.NewRecord(col)
			rec.Set("company", companyID)
			rec.Set("profile", profile.Id)
			rec.Set("kind", item.Kind)
			rec.Set("code", item.Code)
			rec.Set("is_active", item.Active)
			rec.Set("data", item)
			if err := app.Save(rec); err != nil {
				return err
			}
		}
		return writeDocumentAuditRow(app, tenant, time.Now().UTC(), "payroll_recurring_items.saved", "employee_payroll_profile", profile.Id,
			map[string]any{"contact_id": contactID, "item_count": len(items)})
	})
}

func payrollRecurringProfile(app core.App, companyID string, contactID int64) (*core.Record, error) {
	contact, err := findCompanyContactByPublicID(app, companyID, contactID)
	if err != nil {
		return nil, err
	}
	profile, err := payrollFilingProfile(app, companyID, contact.Id)
	if err == nil && profile == nil {
		return nil, ErrDocumentNotFound
	}
	return profile, err
}

func payrollRecurringItemsForProfile(app core.App, profile *core.Record, activeOnly bool) ([]PayrollRecurringItem, error) {
	filter := "company = {:company} && profile = {:profile}"
	if activeOnly {
		filter += " && is_active = true"
	}
	records, err := app.FindRecordsByFilter(payrollRecurringCollection, filter, "kind,code", 0, 0,
		dbx.Params{"company": profile.GetString("company"), "profile": profile.Id})
	if err != nil {
		return nil, err
	}
	out := make([]PayrollRecurringItem, 0, len(records))
	for _, record := range records {
		var i PayrollRecurringItem
		if err := record.UnmarshalJSONField("data", &i); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, nil
}

func recurringFlag(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func recurringPayrollAmount(item PayrollRecurringItem, base int64) (Cents, error) {
	if item.CalcType == "percent_of_gross" {
		return Cents(base).scale(big.NewRat(item.PercentBP, 10000), RoundHalfAwayFromZero)
	}
	return item.AmountCents, nil
}

func recurringPayrollEarnings(items []PayrollRecurringItem, regular int64) ([]PayrollManualEarning, error) {
	var lines []PayrollManualEarning
	for _, item := range items {
		if item.Kind != "earning" {
			continue
		}
		amount, err := recurringPayrollAmount(item, regular)
		if err != nil {
			return nil, err
		}
		if item.SubtractFromSalary {
			amount = -amount
		}
		expenseAdvance := item.Type == "expense_advance"
		net := recurringFlag(item.NetPayOnly, expenseAdvance || item.Code == "reimbursement")
		pension := recurringFlag(item.Pensionable, !expenseAdvance && item.Type != "severance_pay")
		insurable := recurringFlag(item.Insurable, !expenseAdvance && item.Type != "directors_fees" && item.Type != "severance_pay")
		// Independent flag default comes from the earning code, with a
		// normal earning contributing to the QPIP base.
		qpip := !net && recurringFlag(item.QPIPInsurable, true)
		tax := recurringFlag(item.TaxableFederal, !expenseAdvance) || recurringFlag(item.TaxableProvincial, !expenseAdvance)
		lines = append(lines, PayrollManualEarning{
			PayrollManualEarningInput: PayrollManualEarningInput{Code: item.Code, Name: item.Name, AmountCents: amount, ExpenseAccountID: item.ExpenseAccountID},
			Pensionable:               !net && pension, Insurable: !net && insurable, Taxable: !net && tax, QPIPInsurable: &qpip,
			BonusMethod: !net && recurringFlag(item.BonusMethod, item.Type == "bonus"), BasesOnly: item.BasesOnly, NetPayOnly: net, T4Box: item.T4Box,
		})
	}
	return lines, nil
}

func calculatePayrollRecurringAmounts(app core.App, run, profile *core.Record, items []PayrollRecurringItem, base int64) (payrollRecurringCalculation, error) {
	var result payrollRecurringCalculation
	for _, item := range items {
		if item.Kind != "deduction" && item.Kind != "contribution" {
			continue
		}
		amount, err := recurringPayrollAmount(item, base)
		if err != nil {
			return result, err
		}
		if item.AnnualMaximumCents != nil {
			paid, err := payrollRecurringYTDAmount(app, run, profile, item)
			if err != nil {
				return result, err
			}
			amount = min(amount, max(0, *item.AnnualMaximumCents-paid))
		}
		if amount <= 0 {
			continue
		}
		snapshot := PayrollRecurringAmount{Code: item.Code, Name: item.Name, AmountCents: amount, ExpenseAccountID: item.ExpenseAccountID,
			LiabilityAccountID: item.LiabilityAccountID, T4Box: item.T4Box}
		if item.Kind == "deduction" {
			defaultPretax := item.Type == "pension" || item.Type == "savings_plan" || item.Type == "union"
			snapshot.ReducesTaxable = recurringFlag(item.PreTaxFederal, defaultPretax) || recurringFlag(item.PreTaxProvincial, defaultPretax)
			if snapshot.T4Box == "" {
				snapshot.T4Box = map[string]string{"pension": "20", "union": "44", "charitable_donations": "46"}[item.Type]
			}
			result.Voluntary += int64(amount)
			if snapshot.ReducesTaxable {
				result.PreTax += int64(amount)
			}
			result.Deductions = append(result.Deductions, snapshot)
			continue
		}
		benefit := item.Type == "insurance" || item.Type == "auto" || item.Type == "board" || item.Type == "misc_taxable" || item.Type == "allowances"
		if benefit && snapshot.T4Box == "" {
			snapshot.T4Box = "40"
		}
		result.EmployerCost += int64(amount)
		result.Contributions = append(result.Contributions, snapshot)
		pension := recurringFlag(item.Pensionable, benefit)
		insurable := recurringFlag(item.Insurable, false)
		tax := recurringFlag(item.TaxableFederal, benefit) || recurringFlag(item.TaxableProvincial, benefit)
		if pension || insurable || tax {
			result.Earnings = append(result.Earnings, PayrollManualEarning{
				PayrollManualEarningInput: PayrollManualEarningInput{Code: item.Code, Name: item.Name, AmountCents: amount},
				Pensionable:               pension, Insurable: insurable, Taxable: tax, BasesOnly: true,
			})
		}
	}
	return result, nil
}

func payrollRecurringYTDAmount(app core.App, run, profile *core.Record, item PayrollRecurringItem) (Cents, error) {
	column := "i.recurring_deductions"
	if item.Kind == "contribution" {
		column = "i.recurring_contributions"
	}
	date := run.GetString("pay_date")
	var amount Cents
	err := app.DB().NewQuery(`
		SELECT COALESCE(SUM(json_extract(j.value, '$.amount_cents')),0)
		FROM pay_run_items i JOIN pay_runs r ON r.id = i.pay_run AND r.company = i.company
		JOIN json_each(` + column + `) j
		WHERE i.company = {:company} AND i.contact = {:contact} AND json_extract(j.value,'$.code') = {:code}
		  AND r.status IN ('posted','paid') AND r.pay_date >= {:start} AND r.pay_date < {:date}
	`).Bind(dbx.Params{"company": profile.GetString("company"), "contact": profile.GetString("contact"),
		"code": item.Code, "start": date[:4] + "-01-01", "date": date}).Row(&amount)
	return amount, err
}

func saveRecurringPayrollAccruals(app core.App, runItem *core.Record, items []PayrollRecurringItem, gross int64, hoursWorked float64) error {
	col, err := app.FindCollectionByNameOrId(payrollPolicyAccruals)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.Kind != "accrual" {
			continue
		}
		var cents, hours int64
		switch item.CalcBasis {
		case "percent_of_earnings":
			amount, err := Cents(gross).scale(big.NewRat(item.PercentBP, 10000), RoundHalfAwayFromZero)
			if err != nil {
				return err
			}
			cents = int64(amount)
		case "dollars":
			cents = int64(item.AmountCents)
		case "cents_per_hour":
			cents = int64(math.Round(hoursWorked * float64(item.AmountCents)))
		case "percent_of_hours":
			hours = int64(math.Round(hoursWorked * float64(item.PercentBP) / 100))
		default:
			hours = int64(item.AmountCents)
		}
		if cents == 0 && hours == 0 {
			continue
		}
		rec := core.NewRecord(col)
		rec.Set("company", runItem.GetString("company"))
		rec.Set("pay_run_item", runItem.Id)
		rec.Set("code", item.Code)
		rec.Set("name", item.Name)
		rec.Set("amount_cents", cents)
		rec.Set("hours_hundredths", hours)
		for field, id := range map[string]int64{"expense_account": item.ExpenseAccountID, "liability_account": item.LiabilityAccountID} {
			if id > 0 {
				acc, err := payrollAccountInTx(app, runItem.GetString("company"), id, "")
				if err != nil {
					return err
				}
				rec.Set(field, acc.Id)
			}
		}
		if err := app.Save(rec); err != nil {
			return err
		}
	}
	return nil
}

func payrollCompensationBase(regular int64, earnings []PayrollManualEarning) int64 {
	base := regular
	for _, line := range earnings {
		if !line.NetPayOnly && !line.BasesOnly {
			base += int64(line.AmountCents)
		}
	}
	return base
}

func payrollRecurringJournalLines(app core.App, item *core.Record) ([]subledgerJournalLine, error) {
	var deductions, contributions []PayrollRecurringAmount
	if err := item.UnmarshalJSONField("recurring_deductions", &deductions); err != nil {
		return nil, err
	}
	if err := item.UnmarshalJSONField("recurring_contributions", &contributions); err != nil {
		return nil, err
	}
	company := item.GetString("company")
	var lines []subledgerJournalLine
	for _, row := range deductions {
		liability, err := payrollAccountInTx(app, company, row.LiabilityAccountID, "2470")
		if err != nil {
			return nil, err
		}
		lines = append(lines, subledgerJournalLine{account: liability, credit: int64(row.AmountCents), memo: row.Name})
	}
	for _, row := range contributions {
		liability, err := payrollAccountInTx(app, company, row.LiabilityAccountID, "2470")
		if err != nil {
			return nil, err
		}
		expense, err := payrollAccountInTx(app, company, row.ExpenseAccountID, "6260")
		if err != nil {
			return nil, err
		}
		lines = append(lines, subledgerJournalLine{account: expense, debit: int64(row.AmountCents), memo: row.Name},
			subledgerJournalLine{account: liability, credit: int64(row.AmountCents), memo: row.Name})
	}
	return lines, nil
}

func clampPayrollBonus(bases payroll.EarningsBases, preTax int64) payroll.EarningsBases {
	bases.TaxableCents = max(0, bases.TaxableCents)
	bases.BonusTaxableCents = min(bases.BonusTaxableCents, max(0, bases.TaxableCents-preTax))
	return bases
}
