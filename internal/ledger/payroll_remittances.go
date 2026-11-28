package ledger

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
)

const CollectionPayrollRemittances = "payroll_remittances"

type remittanceLeg struct {
	key, code, memo string
}

var remittanceAgencies = map[string]struct {
	name string
	legs []remittanceLeg
}{
	"cra": {"CRA", []remittanceLeg{
		{"total_cpp_cents", "2400", "CPP/CPP2"},
		{"total_ei_cents", "2410", "EI"},
		{"tax_cents", "2420", "Income tax"},
	}},
	"revenu_quebec": {"Revenu Québec", []remittanceLeg{
		{"total_qpp_cents", "2422", "QPP/QPP2"},
		{"total_qpip_cents", "2423", "QPIP"},
		{"quebec_tax_cents", "2421", "Quebec income tax"},
		{"qhsf_cents", "2424", "QHSF"},
		{"cnesst_cents", "2425", "CNESST"},
	}},
	"workers_comp": {"Workers' compensation", []remittanceLeg{
		{"wc_cents", "2426", "Workers' compensation"},
	}},
}

type PayrollRemittanceInput struct {
	Agency        string `json:"agency"`
	PeriodStart   string `json:"period_start"`
	PeriodEnd     string `json:"period_end"`
	DueDate       string `json:"due_date"`
	PaymentDate   string `json:"payment_date"`
	BankAccountID int64  `json:"bank_account_id"`
	Reference     string `json:"reference"`
	Notes         string `json:"notes"`
}

type PayrollRemittanceResult struct {
	PayrollRemittanceInput
	ID             int64            `json:"id"`
	Status         string           `json:"status"`
	Frequency      string           `json:"frequency"`
	TotalCents     Cents            `json:"total_cents"`
	Breakdown      map[string]int64 `json:"breakdown"`
	JournalEntryID int64            `json:"journal_entry_id"`
}

func validatePayrollPeriod(start, end string) error {
	startDate, err := ParseDateOnly(start)
	if err != nil {
		return fmt.Errorf("%w: invalid payroll period start", ErrInvalidDocument)
	}
	endDate, err := ParseDateOnly(end)
	if err != nil || endDate < startDate {
		return fmt.Errorf("%w: invalid payroll period end", ErrInvalidDocument)
	}
	return nil
}

// PayrollRemittanceSummary snapshots effective posted amounts for one agency.
func PayrollRemittanceSummary(app core.App, companyID, agency, start, end string) (map[string]int64, error) {
	spec, ok := remittanceAgencies[agency]
	if !ok {
		return nil, fmt.Errorf("%w: unknown remittance agency", ErrInvalidDocument)
	}
	if err := validatePayrollPeriod(start, end); err != nil {
		return nil, err
	}
	filter := ""
	if agency == "revenu_quebec" {
		filter = " AND pay_run_items.province = 'QC'"
	}
	var rows []*core.Record
	err := app.RecordQuery(CollectionPayRunItems).
		InnerJoin("pay_runs r", dbx.NewExp("r.id = pay_run_items.pay_run AND r.company = pay_run_items.company")).
		Where(dbx.NewExp("pay_run_items.company = {:company} AND r.status IN ('posted', 'paid') AND r.pay_date BETWEEN {:start} AND {:end}"+
			filter, dbx.Params{"company": companyID, "start": start, "end": end})).
		OrderBy("r.pay_date DESC", "r.public_id DESC").All(&rows)
	if err != nil {
		return nil, err
	}
	result := make(map[string]int64)
	employees := make(map[string]struct{})
	var lastRun string
	if len(rows) > 0 {
		lastRun = rows[0].GetString("pay_run")
	}
	fields := map[string]string{}
	switch agency {
	case "cra":
		fields = map[string]string{
			"cpp_ee_cents": "cpp_cents", "cpp_er_cents": "employer_cpp_cents",
			"cpp2_ee_cents": "cpp2_cents", "cpp2_er_cents": "employer_cpp2_cents",
			"ei_ee_cents": "ei_cents", "ei_er_cents": "employer_ei_cents",
			"gross_payroll_cents": "gross_cents", "tax_cents": "federal_tax_cents",
		}
		result["last_period_employee_count"] = 0
	case "revenu_quebec":
		fields = map[string]string{
			"qpp_ee_cents": "qpp_cents", "qpp_er_cents": "employer_qpp_cents",
			"qpip_ee_cents": "qpip_cents", "qpip_er_cents": "employer_qpip_cents",
			"quebec_tax_cents": "quebec_tax_cents", "quebec_gross_cents": "gross_cents",
			"qhsf_cents": "employer_qhsf_cents", "cnesst_cents": "employer_cnesst_cents",
		}
	case "workers_comp":
		fields = map[string]string{"wc_cents": "employer_wc_cents", "gross_assessable_cents": "gross_cents"}
	}
	for key := range fields {
		result[key] = 0
	}
	for _, item := range rows {
		if agency == "workers_comp" && item.GetInt64("employer_wc_cents") <= 0 {
			continue
		}
		employees[item.GetString("contact")] = struct{}{}
		for key, field := range fields {
			result[key] += item.GetInt64(field)
		}
		switch agency {
		case "cra":
			result["tax_cents"] += item.GetInt64("provincial_tax_cents") + item.GetInt64("additional_tax_cents")
			if item.GetString("pay_run") == lastRun {
				result["last_period_employee_count"]++
			}
		case "revenu_quebec":
			result["qpp_ee_cents"] += item.GetInt64("qpp2_cents")
			result["qpp_er_cents"] += item.GetInt64("employer_qpp2_cents")
		}
	}
	result["employee_count"] = int64(len(employees))
	switch agency {
	case "cra":
		result["total_cpp_cents"] = result["cpp_ee_cents"] + result["cpp_er_cents"] + result["cpp2_ee_cents"] + result["cpp2_er_cents"]
		result["total_ei_cents"] = result["ei_ee_cents"] + result["ei_er_cents"]
	case "revenu_quebec":
		result["total_qpp_cents"] = result["qpp_ee_cents"] + result["qpp_er_cents"]
		result["total_qpip_cents"] = result["qpip_ee_cents"] + result["qpip_er_cents"]
	}
	result["remittance_due_cents"] = 0
	for _, leg := range spec.legs {
		result["remittance_due_cents"] += result[leg.key]
	}
	return result, nil
}

func (s *Service) RecordPayrollRemittance(ctx context.Context, actor *access.Principal, companyID string, input PayrollRemittanceInput) (PayrollRemittanceResult, error) {
	if err := validatePayrollPeriod(input.PeriodStart, input.PeriodEnd); err != nil {
		return PayrollRemittanceResult{}, err
	}
	paymentDate, err := ParseDateOnly(input.PaymentDate)
	if err != nil {
		return PayrollRemittanceResult{}, fmt.Errorf("%w: invalid remittance payment date", ErrInvalidDocument)
	}
	if _, err := ParseDateOnly(input.DueDate); err != nil {
		return PayrollRemittanceResult{}, fmt.Errorf("%w: invalid remittance due date", ErrInvalidDocument)
	}
	var result PayrollRemittanceResult
	err = s.app.RunInTransaction(func(app core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(app, actor, companyID, payrollAuthOptions)
		if err != nil {
			return err
		}
		if err := enforceCompanyLockDate(tenant.Company, paymentDate); err != nil {
			return err
		}
		_, err = app.FindFirstRecordByFilter(CollectionPayrollRemittances, "company = {:company} && agency = {:agency} && period_start = {:start} && status = 'paid'",
			dbx.Params{"company": companyID, "agency": input.Agency, "start": input.PeriodStart})
		if err == nil {
			return fmt.Errorf("%w: this payroll period has already been remitted", ErrDocumentConflict)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		breakdown, err := PayrollRemittanceSummary(app, companyID, input.Agency, input.PeriodStart, input.PeriodEnd)
		if err != nil {
			return err
		}
		total := breakdown["remittance_due_cents"]
		if total <= 0 {
			return fmt.Errorf("%w: there is nothing to remit for this period", ErrInvalidDocument)
		}
		bank, err := payrollBankAccount(app, companyID, input.BankAccountID)
		if err != nil {
			return err
		}
		col, err := app.FindCollectionByNameOrId(CollectionPayrollRemittances)
		if err != nil {
			return err
		}
		id, err := NextSequence(app, CollectionPayrollRemittances+".public_id")
		if err != nil {
			return err
		}
		frequency := tenant.Company.GetString("payroll_remittance_frequency")
		if frequency == "" {
			frequency = "monthly"
		}
		record := core.NewRecord(col)
		for key, value := range map[string]any{
			"public_id": id, "company": companyID, "bank_account": bank.Id,
			"agency": input.Agency, "frequency": frequency, "status": "paid",
			"period_start": input.PeriodStart, "period_end": input.PeriodEnd,
			"due_date": input.DueDate, "payment_date": input.PaymentDate,
			"reference": input.Reference, "notes": input.Notes,
			"total_cents": total, "breakdown": breakdown,
		} {
			record.Set(key, value)
		}
		if err := app.Save(record); err != nil {
			if isUniqueConstraintError(err) {
				return fmt.Errorf("%w: this payroll period has already been remitted", ErrDocumentConflict)
			}
			return err
		}
		spec := remittanceAgencies[input.Agency]
		legs := make([]subledgerJournalLine, 0, len(spec.legs)+1)
		for _, leg := range spec.legs {
			amount := breakdown[leg.key]
			if amount == 0 {
				continue
			}
			account, err := payrollAccountInTx(app, companyID, 0, leg.code)
			if err != nil {
				return err
			}
			legs = append(legs, subledgerJournalLine{account: account, debit: amount, memo: leg.memo})
		}
		memo := fmt.Sprintf("%s remittance — %s to %s", spec.name, input.PeriodStart, input.PeriodEnd)
		legs = append(legs, subledgerJournalLine{account: bank, credit: total, memo: memo})
		now := time.Now().UTC()
		journal, journalID, err := postSubledgerJournalInTx(app, tenant, paymentDate, memo, "payroll_remittance", record.Id, legs, now)
		if err != nil {
			return err
		}
		record.Set("journal_entry", journal.Id)
		record.Set("posted_at", now)
		if err := app.Save(record); err != nil {
			return err
		}
		if err := writeDocumentAuditRow(app, tenant, now, "payroll_remittance.posted", "payroll_remittance", record.Id, map[string]any{
			"agency": input.Agency, "period_start": input.PeriodStart, "period_end": input.PeriodEnd,
			"total_cents": total, "breakdown": breakdown, "journal_id": journalID,
		}); err != nil {
			return err
		}
		result = PayrollRemittanceResult{PayrollRemittanceInput: input, ID: id, Status: "paid", Frequency: frequency,
			TotalCents: Cents(total), Breakdown: breakdown, JournalEntryID: journalID}
		return nil
	})
	return result, err
}

func (s *Service) VoidPayrollRemittance(ctx context.Context, actor *access.Principal, companyID string, id int64) error {
	return s.app.RunInTransaction(func(app core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(app, actor, companyID, payrollAuthOptions)
		if err != nil {
			return err
		}
		record, err := findCompanyRecordByPublicID(app, CollectionPayrollRemittances, companyID, id)
		if err != nil {
			return err
		}
		if record.GetString("status") != "paid" || record.GetString("journal_entry") == "" {
			return fmt.Errorf("%w: remittance must be paid before voiding", ErrDocumentConflict)
		}
		now := time.Now().UTC()
		reversal, err := voidSubledgerJournalInTx(app, tenant, record.GetString("journal_entry"), fmt.Sprintf("Void of payroll remittance #%d", id), now)
		if err != nil {
			return err
		}
		record.Set("status", "voided")
		record.Set("voided_at", now)
		if err := app.Save(record); err != nil {
			return err
		}
		return writeDocumentAuditRow(app, tenant, now, "payroll_remittance.voided", "payroll_remittance", record.Id, map[string]any{
			"agency": record.GetString("agency"), "period_start": record.GetString("period_start"), "reversal_id": reversal.GetInt64("public_id"),
		})
	})
}

func payrollBankAccount(app core.App, company string, id int64) (*core.Record, error) {
	bank, err := findCompanyAccount(app, company, id)
	if err != nil || bank == nil || bank.GetString("subtype") != "bank" || !bank.GetBool("is_active") {
		return nil, fmt.Errorf("%w: an active company bank account is required", ErrInvalidDocument)
	}
	return bank, nil
}

type WorkersCompSetting struct {
	RateBP                   int64  `json:"rate_bp"`
	AnnualMaxAssessableCents *Cents `json:"annual_max_assessable_cents"`
	Active                   bool   `json:"active"`
}

func (s *Service) SaveWorkersCompSetting(ctx context.Context, actor *access.Principal, companyID, province string, setting WorkersCompSetting) error {
	province = strings.ToUpper(strings.TrimSpace(province))
	if province == "QC" || setting.RateBP < 0 || setting.RateBP > 10000 ||
		(setting.AnnualMaxAssessableCents != nil && *setting.AnnualMaxAssessableCents < 0) {
		return fmt.Errorf("%w: invalid workers' compensation setting", ErrInvalidDocument)
	}
	return s.app.RunInTransaction(func(app core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(app, actor, companyID, payrollAuthOptions)
		if err != nil {
			return err
		}
		record, err := findWorkersCompSetting(app, companyID, province)
		if errors.Is(err, sql.ErrNoRows) {
			col, err := app.FindCollectionByNameOrId("workers_comp_settings")
			if err != nil {
				return err
			}
			record = core.NewRecord(col)
			record.Set("company", companyID)
			record.Set("province", province)
		} else if err != nil {
			return err
		}
		record.Set("rate_bp", setting.RateBP)
		record.Set("is_active", setting.Active)
		maximum := ""
		if setting.AnnualMaxAssessableCents != nil {
			maximum = strconv.FormatInt(int64(*setting.AnnualMaxAssessableCents), 10)
		}
		record.Set("annual_max_assessable_cents", maximum)
		if err := app.Save(record); err != nil {
			return err
		}
		return writeDocumentAuditRow(app, tenant, time.Now().UTC(), "workers_comp_setting.saved", "workers_comp_setting", record.Id, map[string]any{
			"province": province, "rate_bp": setting.RateBP, "annual_max_assessable_cents": setting.AnnualMaxAssessableCents, "active": setting.Active,
		})
	})
}

func findWorkersCompSetting(app core.App, companyID, province string) (*core.Record, error) {
	return app.FindFirstRecordByFilter("workers_comp_settings", "company = {:company} && province = {:province}",
		dbx.Params{"company": companyID, "province": province})
}

func workersCompLevy(app core.App, companyID string, profile *core.Record, payDate DateOnly, gross int64) (int64, error) {
	province := profile.GetString("province")
	if province == "QC" || profile.GetBool("workers_comp_exempt") || gross <= 0 {
		return 0, nil
	}
	setting, err := findWorkersCompSetting(app, companyID, province)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	var rate int64
	if setting != nil && setting.GetBool("is_active") {
		rate = setting.GetInt64("rate_bp")
	}
	if override := profile.GetString("workers_comp_rate_bp"); override != "" {
		rate, err = strconv.ParseInt(override, 10, 64)
		if err != nil {
			return 0, err
		}
	}
	if rate <= 0 {
		return 0, nil
	}
	if setting != nil && setting.GetString("annual_max_assessable_cents") != "" {
		maximum, err := strconv.ParseInt(setting.GetString("annual_max_assessable_cents"), 10, 64)
		if err != nil {
			return 0, err
		}
		var ytd int64
		err = app.DB().NewQuery(`
			SELECT COALESCE(SUM(i.gross_cents), 0) FROM pay_run_items i
			JOIN pay_runs r ON r.id = i.pay_run AND r.company = i.company
			WHERE i.company = {:company} AND i.contact = {:contact} AND r.status IN ('posted', 'paid')
			AND r.pay_date >= {:start} AND r.pay_date < {:date}
		`).Bind(dbx.Params{
			"company": companyID, "contact": profile.GetString("contact"), "start": string(payDate)[:4] + "-01-01", "date": string(payDate),
		}).Row(&ytd)
		if err != nil {
			return 0, err
		}
		gross = min(gross, max(0, maximum-ytd))
	}
	return (gross*rate + 5000) / 10000, nil
}
