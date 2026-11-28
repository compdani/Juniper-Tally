package ledger

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/payroll"
)

type PayrollManualEarningInput struct {
	Code             string `json:"code"`
	Name             string `json:"name,omitempty"`
	CalcKind         string `json:"calc_kind,omitempty"`
	Hours            string `json:"hours,omitempty"`
	MultiplierBP     int64  `json:"multiplier_bp,omitempty"`
	AmountCents      Cents  `json:"amount_cents,omitempty"`
	ExpenseAccountID int64  `json:"expense_account_id,omitempty"`
}

type PayrollManualEarning struct {
	PayrollManualEarningInput
	Pensionable           bool   `json:"pensionable"`
	Insurable             bool   `json:"insurable"`
	Taxable               bool   `json:"taxable"`
	BonusMethod           bool   `json:"bonus_method"`
	QPIPInsurable         *bool  `json:"qpip_insurable,omitempty"`
	BasesOnly             bool   `json:"bases_only,omitempty"`
	NetPayOnly            bool   `json:"net_pay_only,omitempty"`
	T4Box                 string `json:"t4_box,omitempty"`
	BankedHoursHundredths int64  `json:"banked_hours_hundredths,omitempty"`
}

type payrollManualEarningType struct {
	name                 string
	multiplier           int64
	bonus, reimbursement bool
}

var payrollManualEarningTypes = map[string]payrollManualEarningType{
	"overtime":        {"Overtime (1.5×)", 15000, false, false},
	"overtime_double": {"Overtime (2×)", 20000, false, false},
	"overtime_banked": {"Overtime (bank the hours)", 15000, false, true},
	"stat_holiday":    {"Stat holiday pay", 10000, false, false},
	"sick":            {"Sick pay", 0, false, false},
	"bonus":           {"Bonus", 0, true, false},
	"retro":           {"Retroactive pay", 0, true, false},
	"commission":      {"Commission", 0, false, false},
	"vacation_pay":    {"Vacation pay", 0, false, false},
	"vacation":        {"Vacation taken", 0, false, false},
	"banked":          {"Banked time taken", 10000, false, false},
	"allowance":       {"Taxable allowance", 0, false, false},
	"other":           {"Other earnings", 0, false, false},
	"reimbursement":   {"Reimbursement", 0, false, true},
}

func payrollHourlyRate(company, profile *core.Record) int64 {
	rate := profile.GetInt64("rate_cents")
	switch profile.GetString("pay_type") {
	case "salary":
		annualHours := company.GetInt64("payroll_standard_annual_hours")
		if annualHours <= 0 {
			annualHours = 2080
		}
		rate = (rate + annualHours/2) / annualHours
	case "commission":
		rate = 0
	}
	return rate
}

func resolvePayrollManualEarnings(app core.App, company, profile *core.Record, inputs []PayrollManualEarningInput) ([]PayrollManualEarning, error) {
	rate := payrollHourlyRate(company, profile)
	lines := make([]PayrollManualEarning, 0, len(inputs))
	for _, input := range inputs {
		input.Code = strings.ToLower(strings.TrimSpace(input.Code))
		spec, ok := payrollManualEarningTypes[input.Code]
		policy, err := findPayrollTimeOffPolicy(app, company.Id, input.Code)
		if err != nil {
			return nil, err
		}
		if policy != nil && policy.GetBool("is_active") {
			spec = payrollManualEarningType{name: policy.GetString("name"), reimbursement: !policy.GetBool("paid")}
			ok = true
			input.MultiplierBP = 10000
		} else {
			policy = nil
		}
		if !ok {
			return nil, fmt.Errorf("%w: unsupported manual earning code", ErrInvalidDocument)
		}
		input.Name = strings.TrimSpace(input.Name)
		if input.Name == "" {
			input.Name = spec.name
		}
		if len([]rune(input.Name)) > 255 || input.AmountCents < 0 || input.ExpenseAccountID < 0 {
			return nil, fmt.Errorf("%w: invalid manual earning", ErrInvalidDocument)
		}
		if input.Code == "overtime_banked" {
			line, err := bankedOvertimeEarning(profile, input)
			if err != nil {
				return nil, err
			}
			lines = append(lines, line)
			continue
		}
		if input.ExpenseAccountID > 0 {
			acc, err := payrollAccountInTx(app, company.Id, input.ExpenseAccountID, "6200")
			if err != nil || acc.GetString("type") != "expense" {
				return nil, fmt.Errorf("%w: invalid manual earning expense account", ErrInvalidDocument)
			}
		}
		kind := input.CalcKind
		if kind == "" {
			kind = "amount"
			if spec.multiplier > 0 || input.Hours != "" {
				kind = "hours"
			}
		}
		input.CalcKind = kind
		switch kind {
		case "amount":
			input.Hours = ""
		case "hours":
			hours, err := strconv.ParseFloat(input.Hours, 64)
			if err != nil || hours < 0 || hours > 744 || math.IsNaN(hours) || math.IsInf(hours, 0) {
				return nil, fmt.Errorf("%w: invalid manual earning hours", ErrInvalidDocument)
			}
			if input.MultiplierBP == 0 {
				input.MultiplierBP = spec.multiplier
				if input.MultiplierBP == 0 {
					input.MultiplierBP = 10000
				}
			}
			if input.MultiplierBP < 0 || input.MultiplierBP > 100000 {
				return nil, fmt.Errorf("%w: invalid manual earning multiplier", ErrInvalidDocument)
			}
			scale, err := parseFixedDecimal(input.Hours)
			if err != nil {
				return nil, err
			}
			scale.Mul(scale, big.NewRat(input.MultiplierBP, 10000))
			// The Laravel recipe rounds only after multiplying rate, hours and multiplier.
			amount, err := Cents(rate).scale(scale, RoundHalfAwayFromZero)
			if err != nil {
				return nil, err
			}
			input.AmountCents = amount
		default:
			return nil, fmt.Errorf("%w: invalid manual earning calculation kind", ErrInvalidDocument)
		}
		wage := !spec.reimbursement
		if policy != nil && !policy.GetBool("paid") {
			input.AmountCents = 0
		}
		lines = append(lines, PayrollManualEarning{PayrollManualEarningInput: input, Pensionable: wage, Insurable: wage, Taxable: wage, BonusMethod: spec.bonus})
	}
	return lines, nil
}

func payrollEarningsBases(grossWithoutExtras int64, lines []PayrollManualEarning) (int64, payroll.EarningsBases, float64) {
	gross := grossWithoutExtras
	bases := payroll.EarningsBases{
		PensionableCents: grossWithoutExtras, InsurableCents: grossWithoutExtras, TaxableCents: grossWithoutExtras,
	}
	var insurableHours float64
	qpipInsurable := grossWithoutExtras
	for _, line := range lines {
		amount := int64(line.AmountCents)
		if !line.BasesOnly {
			gross += amount
		}
		if recurringFlag(line.QPIPInsurable, line.Insurable) {
			qpipInsurable += amount
		}
		if line.Pensionable {
			bases.PensionableCents += amount
		}
		if line.Insurable {
			bases.InsurableCents += amount
			if line.Hours != "" && amount > 0 {
				hours, _ := strconv.ParseFloat(line.Hours, 64)
				insurableHours += hours
			}
		}
		if line.Taxable {
			bases.TaxableCents += amount
			if line.BonusMethod {
				bases.BonusTaxableCents += amount
			}
		}
	}
	bases.QPIPInsurableCents = &qpipInsurable
	return gross, bases, insurableHours
}

func bankedOvertimeEarning(profile *core.Record, input PayrollManualEarningInput) (PayrollManualEarning, error) {
	province := profile.GetString("province")
	if !profile.GetBool("banked_overtime_enabled") || province == "NB" || profile.GetString("banked_overtime_agreement_date") == "" {
		return PayrollManualEarning{}, fmt.Errorf("%w: this employee needs an eligible province and recorded agreement for banked overtime", ErrInvalidDocument)
	}
	hours, err := strconv.ParseFloat(input.Hours, 64)
	if err != nil || hours < 0 || hours > 744 || math.IsNaN(hours) || math.IsInf(hours, 0) {
		return PayrollManualEarning{}, fmt.Errorf("%w: invalid banked overtime hours", ErrInvalidDocument)
	}
	multiplier := int64(15000)
	if province == "AB" || province == "YT" {
		multiplier = 10000
	}
	if override := profile.GetString("banked_overtime_multiplier_bp"); override != "" {
		multiplier, err = strconv.ParseInt(override, 10, 64)
		if err != nil {
			return PayrollManualEarning{}, err
		}
	}
	input.AmountCents = 0
	input.CalcKind = "hours"
	input.MultiplierBP = multiplier
	return PayrollManualEarning{PayrollManualEarningInput: input, BankedHoursHundredths: int64(math.Round(hours * float64(multiplier) / 100))}, nil
}

func saveBankedOvertimeAccrual(app core.App, company, item *core.Record, earnings []PayrollManualEarning) error {
	var hours int64
	for _, line := range earnings {
		hours += line.BankedHoursHundredths
	}
	if hours == 0 {
		return nil
	}
	col, err := app.FindCollectionByNameOrId(payrollPolicyAccruals)
	if err != nil {
		return err
	}
	accrual := core.NewRecord(col)
	accrual.Set("company", company.Id)
	accrual.Set("pay_run_item", item.Id)
	accrual.Set("code", "banked")
	accrual.Set("name", "Banked time")
	accrual.Set("hours_hundredths", hours)
	if company.GetBool("payroll_banked_overtime_liability") {
		amount, err := Cents(item.GetInt64("effective_hourly_rate_cents")).scale(big.NewRat(hours, 100), RoundHalfAwayFromZero)
		if err != nil {
			return err
		}
		accrual.Set("amount_cents", int64(amount))
	}
	return app.Save(accrual)
}
