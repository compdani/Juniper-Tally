package ledger

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/payroll"
)

const (
	CollectionEmployeePayrollProfiles = access.CollectionEmployeePayrollProfiles
	CollectionPayRuns                 = access.CollectionPayRuns
	CollectionPayRunItems             = access.CollectionPayRunItems
)

var payrollAuthOptions = access.CompanyAuthOptions{
	AllowedAudiences: []access.ActorKind{
		access.ActorStaff,
		access.ActorAPIKey,
		access.ActorIntegration,
		access.ActorWorker,
	},
	AllSections:    []auth.Section{auth.SectionPayroll},
	RequiredScopes: []string{"payroll:write"},
}

// EmployeePayrollProfileInput creates or updates an employee's payroll profile.
// Plaintext SIN is encrypted with AES-256-GCM before storage and never returned.
type EmployeePayrollProfileInput struct {
	ContactID                   int64              `json:"contact_id"`
	Province                    string             `json:"province"`
	PayFrequency                string             `json:"pay_frequency"`
	PayType                     string             `json:"pay_type"`
	RateCents                   Cents              `json:"rate_cents"`
	FederalTD1Cents             Cents              `json:"federal_td1_cents"`
	ProvincialTD1Cents          Cents              `json:"provincial_td1_cents"`
	VacationRateBps             int                `json:"vacation_rate_bps"`
	CPPExempt                   bool               `json:"cpp_exempt"`
	EIExempt                    bool               `json:"ei_exempt"`
	QPIPExempt                  bool               `json:"qpip_exempt"`
	SIN                         string             `json:"sin,omitempty"`
	Active                      bool               `json:"active"`
	AccrueVacation              bool               `json:"accrue_vacation"`
	IncomeTaxExempt             bool               `json:"income_tax_exempt"`
	FederalClaimZero            bool               `json:"federal_claim_zero"`
	ProvincialClaimZero         bool               `json:"provincial_claim_zero"`
	DateOfBirth                 string             `json:"date_of_birth,omitempty"`
	CPT30ElectionDate           string             `json:"cpt30_election_date,omitempty"`
	AnnualTaxDeductions         Cents              `json:"annual_tax_deductions_cents"`
	AdditionalTax               Cents              `json:"additional_tax_cents"`
	OpeningBalancesAsOf         string             `json:"opening_balances_as_of,omitempty"`
	OpeningYTD                  *PayrollYTDAmounts `json:"opening_ytd,omitempty"`
	WorkersCompExempt           bool               `json:"workers_comp_exempt"`
	WorkersCompRateBP           *int64             `json:"workers_comp_rate_bp"`
	HireDate                    string             `json:"hire_date"`
	EmployeeReference           string             `json:"employee_id"`
	JobTitle                    string             `json:"job_title"`
	DocumentLocale              string             `json:"document_locale"`
	DentalBenefitsCode          int                `json:"dental_benefits_code"`
	DefaultHoursPerPeriod       float64            `json:"default_hours_per_period"`
	IndianActExempt             bool               `json:"indian_act_exempt"`
	BankedOvertimeEnabled       bool               `json:"banked_overtime_enabled"`
	BankedOvertimeAgreementDate string             `json:"banked_overtime_agreement_date"`
	BankedOvertimeMultiplierBP  *int64             `json:"banked_overtime_multiplier_bp"`
}

// EmployeePayrollProfileResult never exposes raw or encrypted SIN values.
type EmployeePayrollProfileResult struct {
	ID                 int64  `json:"id"`
	ContactID          int64  `json:"contact_id"`
	Province           string `json:"province"`
	PayFrequency       string `json:"pay_frequency"`
	PayType            string `json:"pay_type"`
	RateCents          Cents  `json:"rate_cents"`
	FederalTD1Cents    Cents  `json:"federal_td1_cents"`
	ProvincialTD1Cents Cents  `json:"provincial_td1_cents"`
	VacationRateBps    int    `json:"vacation_rate_bps"`
	CPPExempt          bool   `json:"cpp_exempt"`
	EIExempt           bool   `json:"ei_exempt"`
	QPIPExempt         bool   `json:"qpip_exempt"`
	HasSIN             bool   `json:"has_sin"`
	Active             bool   `json:"active"`
}

// PayRunLineInput optionally specifies hours or override earnings for one employee.
type PayRunLineInput struct {
	ContactID       int64                       `json:"contact_id"`
	Hours           string                      `json:"hours,omitempty"`
	RegularPayCents Cents                       `json:"regular_pay_cents,omitempty"`
	ManualEarnings  []PayrollManualEarningInput `json:"manual_earnings,omitempty"`
}

// PayRunInput creates and calculates a pay run for a pay period.
type PayRunInput struct {
	PayRunNo      string            `json:"pay_run_no"`
	PayFrequency  string            `json:"pay_frequency"`
	PeriodStart   string            `json:"period_start"`
	PeriodEnd     string            `json:"period_end"`
	PayDate       string            `json:"pay_date"`
	BankAccountID int64             `json:"bank_account_id,omitempty"`
	Items         []PayRunLineInput `json:"items"`
}

// PayRunItemResult is one employee's calculated pay stub inside a pay run.
type PayRunItemResult struct {
	ID                       int64                    `json:"id"`
	ContactID                int64                    `json:"contact_id"`
	Province                 string                   `json:"province"`
	Hours                    string                   `json:"hours"`
	RegularPayCents          Cents                    `json:"regular_pay_cents"`
	VacationPayCents         Cents                    `json:"vacation_pay_cents"`
	VacationAccruedCents     Cents                    `json:"vacation_accrued_cents"`
	AdditionalTaxCents       Cents                    `json:"additional_tax_cents"`
	GrossCents               Cents                    `json:"gross_cents"`
	CPPCents                 Cents                    `json:"cpp_cents"`
	CPP2Cents                Cents                    `json:"cpp2_cents"`
	QPPCents                 Cents                    `json:"qpp_cents"`
	QPP2Cents                Cents                    `json:"qpp2_cents"`
	EICents                  Cents                    `json:"ei_cents"`
	QPIPCents                Cents                    `json:"qpip_cents"`
	FederalTaxCents          Cents                    `json:"federal_tax_cents"`
	ProvincialTaxCents       Cents                    `json:"provincial_tax_cents"`
	QuebecTaxCents           Cents                    `json:"quebec_tax_cents"`
	NetPayCents              Cents                    `json:"net_pay_cents"`
	EmployerCPPCents         Cents                    `json:"employer_cpp_cents"`
	EmployerCPP2Cents        Cents                    `json:"employer_cpp2_cents"`
	EmployerQPPCents         Cents                    `json:"employer_qpp_cents"`
	EmployerQPP2Cents        Cents                    `json:"employer_qpp2_cents"`
	EmployerEICents          Cents                    `json:"employer_ei_cents"`
	EmployerQPIPCents        Cents                    `json:"employer_qpip_cents"`
	EmployerQHSFCents        Cents                    `json:"employer_qhsf_cents"`
	EmployerCNESSTCents      Cents                    `json:"employer_cnesst_cents"`
	EmployerWorkersCompCents Cents                    `json:"employer_wc_cents"`
	ManualEarnings           []PayrollManualEarning   `json:"manual_earnings,omitempty"`
	RecurringEarnings        []PayrollManualEarning   `json:"recurring_earnings,omitempty"`
	RecurringDeductions      []PayrollRecurringAmount `json:"recurring_deductions,omitempty"`
	RecurringContributions   []PayrollRecurringAmount `json:"recurring_contributions,omitempty"`
}

// PayRunResult is the full projection of a pay run and its employee items.
type PayRunResult struct {
	ID                         int64              `json:"id"`
	PayRunNo                   string             `json:"pay_run_no"`
	PayFrequency               string             `json:"pay_frequency"`
	PeriodStart                string             `json:"period_start"`
	PeriodEnd                  string             `json:"period_end"`
	PayDate                    string             `json:"pay_date"`
	Status                     string             `json:"status"`
	GrossCents                 Cents              `json:"gross_cents"`
	EmployeeDeductionsCents    Cents              `json:"employee_deductions_cents"`
	NetCents                   Cents              `json:"net_cents"`
	EmployerContributionsCents Cents              `json:"employer_contributions_cents"`
	JournalEntryID             int64              `json:"journal_entry_id,omitempty"`
	Items                      []PayRunItemResult `json:"items"`
}

// PayRunPostingAccounts configures the expense and liability accounts for posting a pay run.
type PayRunPostingAccounts struct {
	WagesExpenseAccountID        int64 `json:"wages_expense_account_id"`
	EmployerTaxExpenseAccountID  int64 `json:"employer_tax_expense_account_id"`
	EmployerEIExpenseAccountID   int64 `json:"employer_ei_expense_account_id,omitempty"`
	EmployerQPIPExpenseAccountID int64 `json:"employer_qpip_expense_account_id,omitempty"`
	CPPPayableAccountID          int64 `json:"cpp_payable_account_id,omitempty"`
	QPPPayableAccountID          int64 `json:"qpp_payable_account_id,omitempty"`
	EIPayableAccountID           int64 `json:"ei_payable_account_id,omitempty"`
	QPIPPayableAccountID         int64 `json:"qpip_payable_account_id,omitempty"`
	IncomeTaxPayableAccountID    int64 `json:"income_tax_payable_account_id,omitempty"`
	QuebecTaxPayableAccountID    int64 `json:"quebec_tax_payable_account_id,omitempty"`
	NetPayClearingAccountID      int64 `json:"net_pay_clearing_account_id"`
	VacationExpenseAccountID     int64 `json:"vacation_expense_account_id,omitempty"`
	VacationPayableAccountID     int64 `json:"vacation_payable_account_id,omitempty"`
}

// SaveEmployeePayrollProfile creates or updates one employee's payroll profile,
// encrypting any supplied SIN at rest and auditing the save without logging SIN.
func (s *Service) SaveEmployeePayrollProfile(ctx context.Context, actor *access.Principal, companyID string, input EmployeePayrollProfileInput) (EmployeePayrollProfileResult, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return EmployeePayrollProfileResult{}, access.ErrInvalidActor
	}
	if payroll.PayPeriodsForFrequency(input.PayFrequency) == 0 {
		return EmployeePayrollProfileResult{}, fmt.Errorf("%w: unsupported pay_frequency %q", ErrInvalidDocument, input.PayFrequency)
	}
	if input.PayType != "salary" && input.PayType != "hourly" && input.PayType != "commission" {
		return EmployeePayrollProfileResult{}, fmt.Errorf("%w: pay_type must be salary, hourly or commission", ErrInvalidDocument)
	}
	if input.RateCents < 0 || input.VacationRateBps < 0 || input.VacationRateBps > 2500 {
		return EmployeePayrollProfileResult{}, fmt.Errorf("%w: invalid rate or vacation_rate_bps", ErrInvalidDocument)
	}
	for _, date := range []string{input.OpeningBalancesAsOf, input.DateOfBirth, input.CPT30ElectionDate, input.HireDate, input.BankedOvertimeAgreementDate} {
		if date != "" {
			if _, err := ParseDateOnly(date); err != nil {
				return EmployeePayrollProfileResult{}, fmt.Errorf("%w: invalid payroll profile date", ErrInvalidDocument)
			}
		}
	}
	if input.AdditionalTax < 0 || input.AnnualTaxDeductions < 0 {
		return EmployeePayrollProfileResult{}, fmt.Errorf("%w: invalid payroll tax amounts", ErrInvalidDocument)
	}
	if input.WorkersCompRateBP != nil && (*input.WorkersCompRateBP < 0 || *input.WorkersCompRateBP > 10000) {
		return EmployeePayrollProfileResult{}, fmt.Errorf("%w: invalid workers' compensation rate", ErrInvalidDocument)
	}
	if input.DentalBenefitsCode < 0 || input.DentalBenefitsCode > 5 || input.DefaultHoursPerPeriod < 0 || input.DefaultHoursPerPeriod > 744 {
		return EmployeePayrollProfileResult{}, fmt.Errorf("%w: invalid dental code or period hours", ErrInvalidDocument)
	}
	if input.BankedOvertimeMultiplierBP != nil && (*input.BankedOvertimeMultiplierBP <= 0 || *input.BankedOvertimeMultiplierBP > 100000) {
		return EmployeePayrollProfileResult{}, fmt.Errorf("%w: invalid banked overtime multiplier", ErrInvalidDocument)
	}
	sin, err := payroll.NormalizeSIN(input.SIN)
	if err != nil {
		return EmployeePayrollProfileResult{}, fmt.Errorf("%w: %w", ErrInvalidDocument, err)
	}
	if input.OpeningYTD != nil {
		if input.OpeningBalancesAsOf == "" {
			return EmployeePayrollProfileResult{}, fmt.Errorf("%w: an opening balance date is required", ErrInvalidDocument)
		}
		for _, field := range input.OpeningYTD.fields() {
			if *field.value < 0 {
				return EmployeePayrollProfileResult{}, fmt.Errorf("%w: %s cannot be negative", ErrInvalidDocument, field.name)
			}
		}
	}

	var out EmployeePayrollProfileResult
	txErr := s.app.RunInTransaction(func(txApp core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(txApp, actor, companyID, payrollAuthOptions)
		if err != nil {
			return err
		}
		contactRec, err := findCompanyContactByPublicID(txApp, tenant.Company.Id, input.ContactID)
		if err != nil {
			return err
		}
		if !contactRec.GetBool("is_employee") {
			return fmt.Errorf("%w: contact %d is not an employee", ErrInvalidDocument, input.ContactID)
		}

		existing, _ := txApp.FindFirstRecordByFilter(
			CollectionEmployeePayrollProfiles,
			"company = {:company} && contact = {:contact}",
			dbx.Params{"company": tenant.Company.Id, "contact": contactRec.Id},
		)
		var rec *core.Record
		if existing != nil {
			rec = existing
		} else {
			col, err := txApp.FindCollectionByNameOrId(CollectionEmployeePayrollProfiles)
			if err != nil {
				return err
			}
			pubID, err := NextSequence(txApp, "employee_payroll_profiles.public_id")
			if err != nil {
				return err
			}
			rec = core.NewRecord(col)
			rec.Set("public_id", pubID)
			rec.Set("company", tenant.Company.Id)
			rec.Set("contact", contactRec.Id)
		}

		rec.Set("province", strings.ToUpper(strings.TrimSpace(input.Province)))
		rec.Set("pay_frequency", input.PayFrequency)
		rec.Set("pay_type", input.PayType)
		rec.Set("rate_cents", int64(input.RateCents))
		rec.Set("federal_td1_cents", int64(input.FederalTD1Cents))
		rec.Set("provincial_td1_cents", int64(input.ProvincialTD1Cents))
		rec.Set("vacation_rate_bps", input.VacationRateBps)
		rec.Set("cpp_exempt", input.CPPExempt)
		rec.Set("ei_exempt", input.EIExempt)
		rec.Set("qpip_exempt", input.QPIPExempt)
		rec.Set("is_active", input.Active)
		rec.Set("accrue_vacation", input.AccrueVacation)
		rec.Set("income_tax_exempt", input.IncomeTaxExempt)
		rec.Set("federal_claim_zero", input.FederalClaimZero)
		rec.Set("provincial_claim_zero", input.ProvincialClaimZero)
		rec.Set("date_of_birth", input.DateOfBirth)
		rec.Set("cpt30_election_date", input.CPT30ElectionDate)
		rec.Set("annual_tax_deductions_cents", input.AnnualTaxDeductions)
		rec.Set("additional_tax_cents", input.AdditionalTax)
		rec.Set("workers_comp_exempt", input.WorkersCompExempt)
		rec.Set("hire_date", input.HireDate)
		rec.Set("employee_id", input.EmployeeReference)
		rec.Set("job_title", input.JobTitle)
		rec.Set("document_locale", input.DocumentLocale)
		rec.Set("dental_benefits_code", input.DentalBenefitsCode)
		rec.Set("default_hours_per_period", input.DefaultHoursPerPeriod)
		rec.Set("indian_act_exempt", input.IndianActExempt)
		rec.Set("banked_overtime_enabled", input.BankedOvertimeEnabled)
		rec.Set("banked_overtime_agreement_date", input.BankedOvertimeAgreementDate)
		multiplier := ""
		if input.BankedOvertimeMultiplierBP != nil {
			multiplier = strconv.FormatInt(*input.BankedOvertimeMultiplierBP, 10)
		}
		rec.Set("banked_overtime_multiplier_bp", multiplier)
		if input.WorkersCompRateBP != nil {
			rec.Set("workers_comp_rate_bp", strconv.FormatInt(*input.WorkersCompRateBP, 10))
		} else {
			rec.Set("workers_comp_rate_bp", "")
		}
		if input.OpeningYTD != nil {
			rec.Set("opening_balances_as_of", input.OpeningBalancesAsOf)
			for _, field := range input.OpeningYTD.fields() {
				rec.Set("opening_"+field.name, int64(*field.value))
			}
		}
		if sin != "" {
			enc, err := payroll.EncryptSIN(txApp.EncryptionEnv(), tenant.Company.Id, contactRec.Id, sin)
			if err != nil {
				return err
			}
			rec.Set("sin_encrypted", enc)
		} else if strings.TrimSpace(input.SIN) != "" {
			rec.Set("sin_encrypted", "")
		}
		if err := txApp.Save(rec); err != nil {
			return err
		}
		if err := writeDocumentAuditRow(txApp, tenant, time.Now().UTC(), "payroll_profile.saved", "employee_payroll_profile", rec.Id, map[string]any{
			"contact_id":    input.ContactID,
			"province":      rec.GetString("province"),
			"pay_frequency": input.PayFrequency,
		}); err != nil {
			return err
		}
		out = EmployeePayrollProfileResult{
			ID:                 int64(rec.GetFloat("public_id")),
			ContactID:          input.ContactID,
			Province:           rec.GetString("province"),
			PayFrequency:       rec.GetString("pay_frequency"),
			PayType:            rec.GetString("pay_type"),
			RateCents:          Cents(int64(rec.GetFloat("rate_cents"))),
			FederalTD1Cents:    Cents(int64(rec.GetFloat("federal_td1_cents"))),
			ProvincialTD1Cents: Cents(int64(rec.GetFloat("provincial_td1_cents"))),
			VacationRateBps:    rec.GetInt("vacation_rate_bps"),
			CPPExempt:          rec.GetBool("cpp_exempt"),
			EIExempt:           rec.GetBool("ei_exempt"),
			QPIPExempt:         rec.GetBool("qpip_exempt"),
			HasSIN:             rec.GetString("sin_encrypted") != "",
			Active:             rec.GetBool("is_active"),
		}
		return nil
	})
	if txErr != nil {
		return EmployeePayrollProfileResult{}, txErr
	}
	return out, nil
}

// CreateAndCalculatePayRun creates a pay run and calculates exact statutory
// deductions for every requested employee using live calendar-year YTD totals.
func (s *Service) CreateAndCalculatePayRun(ctx context.Context, actor *access.Principal, companyID string, input PayRunInput) (PayRunResult, error) {
	return s.calculatePayRun(ctx, actor, companyID, 0, input)
}

func (s *Service) RecalculatePayRun(ctx context.Context, actor *access.Principal, companyID string, id int64, input PayRunInput) (PayRunResult, error) {
	if id <= 0 {
		return PayRunResult{}, ErrInvalidDocument
	}
	return s.calculatePayRun(ctx, actor, companyID, id, input)
}

func (s *Service) calculatePayRun(ctx context.Context, actor *access.Principal, companyID string, existingID int64, input PayRunInput) (PayRunResult, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return PayRunResult{}, access.ErrInvalidActor
	}
	periods := payroll.PayPeriodsForFrequency(input.PayFrequency)
	if periods == 0 {
		return PayRunResult{}, fmt.Errorf("%w: unsupported pay_frequency %q", ErrInvalidDocument, input.PayFrequency)
	}
	pStart, err := ParseDateOnly(strings.TrimSpace(input.PeriodStart))
	if err != nil {
		return PayRunResult{}, fmt.Errorf("%w: invalid period_start", ErrInvalidDocument)
	}
	pEnd, err := ParseDateOnly(strings.TrimSpace(input.PeriodEnd))
	if err != nil || string(pEnd) < string(pStart) {
		return PayRunResult{}, fmt.Errorf("%w: period_end must be on or after period_start", ErrInvalidDocument)
	}
	payDate, err := ParseDateOnly(strings.TrimSpace(input.PayDate))
	if err != nil {
		return PayRunResult{}, fmt.Errorf("%w: invalid pay_date", ErrInvalidDocument)
	}
	if len(input.Items) == 0 {
		return PayRunResult{}, fmt.Errorf("%w: pay run requires at least one employee line", ErrInvalidDocument)
	}

	var out PayRunResult
	txErr := s.app.RunInTransaction(func(txApp core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(txApp, actor, companyID, payrollAuthOptions)
		if err != nil {
			return err
		}

		runCol, err := txApp.FindCollectionByNameOrId(CollectionPayRuns)
		if err != nil {
			return err
		}
		itemCol, err := txApp.FindCollectionByNameOrId(CollectionPayRunItems)
		if err != nil {
			return err
		}
		runPubID := existingID
		runNo := strings.TrimSpace(input.PayRunNo)
		var runRec *core.Record
		if existingID != 0 {
			runRec, err = findCompanyRecordByPublicID(txApp, CollectionPayRuns, tenant.Company.Id, existingID)
			if err != nil {
				return err
			}
			if status := runRec.GetString("status"); status != "draft" && status != "calculated" {
				return fmt.Errorf("%w: only draft or calculated runs can be edited", ErrDocumentConflict)
			}
			if runNo == "" {
				runNo = runRec.GetString("pay_run_no")
			}
			oldItems, err := payrollRunItems(txApp, runRec)
			if err != nil {
				return err
			}
			for _, item := range oldItems {
				if err := txApp.Delete(item); err != nil {
					return err
				}
			}
		} else {
			runPubID, err = NextSequence(txApp, "pay_runs.public_id")
			if err != nil {
				return err
			}
			runRec = core.NewRecord(runCol)
		}
		if runNo == "" {
			seq, err := NextSequence(txApp, "company:"+tenant.Company.Id+":pay_run_no")
			if err != nil {
				return err
			}
			runNo = fmt.Sprintf("PR-%06d", seq)
		}

		runRec.Set("public_id", runPubID)
		runRec.Set("company", tenant.Company.Id)
		runRec.Set("pay_run_no", runNo)
		runRec.Set("pay_frequency", input.PayFrequency)
		runRec.Set("period_start", string(pStart))
		runRec.Set("period_end", string(pEnd))
		runRec.Set("pay_date", string(payDate))
		runRec.Set("bank_account", "")
		if input.BankAccountID > 0 {
			bank, err := payrollBankAccount(txApp, tenant.Company.Id, input.BankAccountID)
			if err != nil {
				return err
			}
			runRec.Set("bank_account", bank.Id)
		}
		runRec.Set("status", "calculated")
		if err := txApp.Save(runRec); err != nil {
			if isUniqueConstraintError(err) {
				return fmt.Errorf("%w: pay_run_no %q already exists", ErrDocumentConflict, runNo)
			}
			return err
		}

		var totGross, totDed, totNet, totEr int64
		items := make([]PayRunItemResult, 0, len(input.Items))

		for _, line := range input.Items {
			contactRec, err := findCompanyContactByPublicID(txApp, tenant.Company.Id, line.ContactID)
			if err != nil {
				return err
			}
			prof, err := txApp.FindFirstRecordByFilter(
				CollectionEmployeePayrollProfiles,
				"company = {:company} && contact = {:contact}",
				dbx.Params{"company": tenant.Company.Id, "contact": contactRec.Id},
			)
			if err != nil || !prof.GetBool("is_active") || prof.GetString("pay_frequency") != input.PayFrequency {
				return fmt.Errorf("%w: employee %d has no active profile for this frequency", ErrInvalidDocument, line.ContactID)
			}
			regular := int64(line.RegularPayCents)
			hoursStr := strings.TrimSpace(line.Hours)
			if regular == 0 {
				rate := Cents(int64(prof.GetFloat("rate_cents")))
				switch prof.GetString("pay_type") {
				case "hourly":
					if hoursStr == "" {
						return fmt.Errorf("%w: hours required for hourly employee %d", ErrInvalidDocument, line.ContactID)
					}
					calc, err := rate.MultiplyDecimal(hoursStr, RoundHalfAwayFromZero)
					if err != nil {
						return fmt.Errorf("%w: invalid hours", ErrInvalidDocument)
					}
					regular = int64(calc)
				case "salary":
					// Annual salary divided by pay periods per year (half-away-from-zero).
					regular = (int64(rate) + int64(periods)/2) / int64(periods)
				}
			}
			if regular < 0 {
				return fmt.Errorf("%w: employee %d has negative regular pay", ErrInvalidDocument, line.ContactID)
			}
			earnings, err := resolvePayrollManualEarnings(txApp, tenant.Company, prof, line.ManualEarnings)
			if err != nil {
				return err
			}
			recurring, err := payrollRecurringItemsForProfile(txApp, prof, true)
			if err != nil {
				return err
			}
			recurringEarnings, err := recurringPayrollEarnings(recurring, regular)
			if err != nil {
				return err
			}
			allEarnings := append(append([]PayrollManualEarning{}, earnings...), recurringEarnings...)
			vacationable := payrollCompensationBase(regular, allEarnings)
			if vacationable < 0 {
				return fmt.Errorf("%w: negative reportable earnings", ErrInvalidDocument)
			}
			vacBps := int64(prof.GetInt("vacation_rate_bps"))
			vacPay := (vacationable*vacBps + 5000) / 10000
			var vacationAccrued int64
			if prof.GetBool("accrue_vacation") {
				vacationAccrued, vacPay = vacPay, 0
			}
			grossForPercent := vacationable + vacPay
			extras, err := calculatePayrollRecurringAmounts(txApp, runRec, prof, recurring, grossForPercent)
			if err != nil {
				return err
			}
			recurringEarnings = append(recurringEarnings, extras.Earnings...)
			allEarnings = append(allEarnings, extras.Earnings...)
			gross, bases, extraInsurableHours := payrollEarningsBases(regular+vacPay, allEarnings)
			bonusTaxable := bases.BonusTaxableCents
			bases = clampPayrollBonus(bases, extras.PreTax)
			var taxableBenefits int64
			for _, earning := range recurringEarnings {
				if earning.BasesOnly && earning.Taxable {
					taxableBenefits += int64(earning.AmountCents)
				}
			}

			ytd, err := payrollYTD(txApp, runRec, prof)
			if err != nil {
				return err
			}

			fedTD1 := int64(prof.GetFloat("federal_td1_cents"))
			if fedTD1 == 0 && !prof.GetBool("federal_claim_zero") {
				fedTD1 = -1 // use default statutory BPA
			}
			provTD1 := int64(prof.GetFloat("provincial_td1_cents"))
			if provTD1 == 0 && !prof.GetBool("provincial_claim_zero") {
				provTD1 = -1
			}
			ytdPensEmp := ytd.CPP
			ytdPens2Emp := ytd.CPP2
			if prof.GetString("province") == "QC" {
				ytdPensEmp = ytd.QPP
				ytdPens2Emp = ytd.QPP2
			}

			calc, err := payroll.CalculatePeriod(payroll.PeriodInput{
				PayDate:                  string(payDate),
				Province:                 prof.GetString("province"),
				PayPeriodsPerYear:        periods,
				GrossEarningsCents:       gross,
				Bases:                    &bases,
				DeductionsPerPeriodCents: extras.PreTax,
				VoluntaryDeductionsCents: extras.Voluntary,
				FederalClaimCents:        fedTD1,
				ProvincialClaimCents:     provTD1,
				YTDPensionableCents:      int64(ytd.Pensionable),
				YTDCPPEmployeeCents:      int64(ytdPensEmp),
				YTDCPP2EmployeeCents:     int64(ytdPens2Emp),
				YTDEIEmployeeCents:       int64(ytd.EI),
				YTDInsurableCents:        int64(ytd.Insurable),
				YTDQPIPEmployeeCents:     int64(ytd.QPIP),
				YTDQPIPInsurableCents:    int64(ytd.QPIPInsurable),
				YTDBonusTaxableCents:     ytd.BonusTaxableCents,
				CPPExempt:                prof.GetBool("cpp_exempt"),
				EIExempt:                 prof.GetBool("ei_exempt"),
				QPIPExempt:               prof.GetBool("qpip_exempt"),
				DateOfBirth:              prof.GetString("date_of_birth"),
				CPT30ElectionDate:        prof.GetString("cpt30_election_date"),
				IncomeTaxExempt:          prof.GetBool("income_tax_exempt") || prof.GetBool("indian_act_exempt"),
				AnnualDeductionsCents:    prof.GetInt64("annual_tax_deductions_cents"),
				AdditionalTaxCents:       prof.GetInt64("additional_tax_cents"),
			})
			if err != nil {
				return fmt.Errorf("%w: %v", ErrInvalidDocument, err)
			}

			var qhsf, cnesst int64
			if prof.GetString("province") == "QC" {
				qhsf = (gross*tenant.Company.GetInt64("qhsf_rate_bp") + 5000) / 10000
				cnesst = (calc.InsurableUsedCents*tenant.Company.GetInt64("cnesst_rate_bp") + 5000) / 10000
			}
			wc, err := workersCompLevy(txApp, tenant.Company.Id, prof, payDate, gross)
			if err != nil {
				return err
			}
			itemPubID, err := NextSequence(txApp, "pay_run_items.public_id")
			if err != nil {
				return err
			}
			ir := core.NewRecord(itemCol)
			ir.Set("public_id", itemPubID)
			ir.Set("company", tenant.Company.Id)
			ir.Set("pay_run", runRec.Id)
			ir.Set("contact", contactRec.Id)
			ir.Set("province", prof.GetString("province"))
			ir.Set("effective_hourly_rate_cents", payrollHourlyRate(tenant.Company, prof))
			ir.Set("manual_earnings", earnings)
			ir.Set("recurring_earnings", recurringEarnings)
			ir.Set("recurring_deductions", extras.Deductions)
			ir.Set("recurring_contributions", extras.Contributions)
			ir.Set("taxable_benefit_cents", taxableBenefits)
			ir.Set("voluntary_deductions_cents", extras.Voluntary)
			ir.Set("bonus_taxable_cents", bonusTaxable)
			insurableHours := prof.GetFloat("default_hours_per_period")
			var hoursWorked float64
			if hoursStr != "" {
				ir.Set("hours", hoursStr)
				insurableHours, err = strconv.ParseFloat(hoursStr, 64)
				if err != nil || insurableHours < 0 || insurableHours > 744 {
					return fmt.Errorf("%w: invalid pay period hours", ErrInvalidDocument)
				}
				hoursWorked = insurableHours
			}
			if prof.GetString("pay_type") == "hourly" {
				insurableHours += extraInsurableHours
			}
			ir.Set("insurable_hours", insurableHours)
			if !prof.GetBool("ei_exempt") {
				ir.Set("roe_insurable_earnings_cents", max(0, bases.InsurableCents))
			}
			ir.Set("indian_act_exempt", prof.GetBool("indian_act_exempt"))
			ir.Set("regular_pay_cents", regular)
			ir.Set("vacation_pay_cents", vacPay)
			ir.Set("vacation_accrued_cents", vacationAccrued)
			ir.Set("pensionable_cents", calc.PensionableUsedCents)
			ir.Set("insurable_cents", calc.InsurableUsedCents)
			ir.Set("qpip_insurable_cents", calc.QPIPInsurableUsedCents)
			ir.Set("additional_tax_cents", calc.AdditionalTaxCents)
			ir.Set("ytd_basis_hash", ytd.fingerprint())
			ir.Set("gross_cents", calc.GrossCents)
			ir.Set("cpp_cents", calc.CPPEmployeeCents)
			ir.Set("cpp2_cents", calc.CPP2EmployeeCents)
			ir.Set("qpp_cents", calc.QPPEmployeeCents)
			ir.Set("qpp2_cents", calc.QPP2EmployeeCents)
			ir.Set("ei_cents", calc.EIEmployeeCents)
			ir.Set("qpip_cents", calc.QPIPEmployeeCents)
			ir.Set("federal_tax_cents", calc.FederalTaxCents)
			ir.Set("provincial_tax_cents", calc.ProvincialTaxCents)
			ir.Set("quebec_tax_cents", calc.QuebecTaxCents)
			ir.Set("net_pay_cents", calc.NetPayCents)
			ir.Set("employer_cpp_cents", calc.CPPEmployerCents)
			ir.Set("employer_cpp2_cents", calc.CPP2EmployerCents)
			ir.Set("employer_qpp_cents", calc.QPPEmployerCents)
			ir.Set("employer_qpp2_cents", calc.QPP2EmployerCents)
			ir.Set("employer_ei_cents", calc.EIEmployerCents)
			ir.Set("employer_qpip_cents", calc.QPIPEmployerCents)
			ir.Set("employer_qhsf_cents", qhsf)
			ir.Set("employer_cnesst_cents", cnesst)
			ir.Set("employer_wc_cents", wc)
			if err := txApp.Save(ir); err != nil {
				return err
			}
			if err := snapshotPayrollPolicyAccruals(txApp, runRec, ir, prof, hoursWorked, grossForPercent); err != nil {
				return err
			}
			if err := saveRecurringPayrollAccruals(txApp, ir, recurring, grossForPercent, hoursWorked); err != nil {
				return err
			}
			if err := saveBankedOvertimeAccrual(txApp, tenant.Company, ir, earnings); err != nil {
				return err
			}

			totGross += calc.GrossCents
			totDed += calc.TotalEmployeeDedCents
			totNet += calc.NetPayCents
			totEr += calc.TotalEmployerContrCents + qhsf + cnesst + wc + extras.EmployerCost
			items = append(items, PayRunItemResult{
				ID:                       itemPubID,
				ContactID:                line.ContactID,
				Province:                 prof.GetString("province"),
				Hours:                    hoursStr,
				RegularPayCents:          Cents(regular),
				VacationPayCents:         Cents(vacPay),
				VacationAccruedCents:     Cents(vacationAccrued),
				AdditionalTaxCents:       Cents(calc.AdditionalTaxCents),
				GrossCents:               Cents(calc.GrossCents),
				CPPCents:                 Cents(calc.CPPEmployeeCents),
				CPP2Cents:                Cents(calc.CPP2EmployeeCents),
				QPPCents:                 Cents(calc.QPPEmployeeCents),
				QPP2Cents:                Cents(calc.QPP2EmployeeCents),
				EICents:                  Cents(calc.EIEmployeeCents),
				QPIPCents:                Cents(calc.QPIPEmployeeCents),
				FederalTaxCents:          Cents(calc.FederalTaxCents),
				ProvincialTaxCents:       Cents(calc.ProvincialTaxCents),
				QuebecTaxCents:           Cents(calc.QuebecTaxCents),
				NetPayCents:              Cents(calc.NetPayCents),
				EmployerCPPCents:         Cents(calc.CPPEmployerCents),
				EmployerCPP2Cents:        Cents(calc.CPP2EmployerCents),
				EmployerQPPCents:         Cents(calc.QPPEmployerCents),
				EmployerQPP2Cents:        Cents(calc.QPP2EmployerCents),
				EmployerEICents:          Cents(calc.EIEmployerCents),
				EmployerQPIPCents:        Cents(calc.QPIPEmployerCents),
				EmployerQHSFCents:        Cents(qhsf),
				EmployerCNESSTCents:      Cents(cnesst),
				EmployerWorkersCompCents: Cents(wc),
				ManualEarnings:           earnings,
				RecurringEarnings:        recurringEarnings,
				RecurringDeductions:      extras.Deductions,
				RecurringContributions:   extras.Contributions,
			})
		}

		runRec.Set("gross_cents", totGross)
		runRec.Set("employee_deductions_cents", totDed)
		runRec.Set("net_cents", totNet)
		runRec.Set("employer_contributions_cents", totEr)
		if err := txApp.Save(runRec); err != nil {
			return err
		}

		out = PayRunResult{
			ID:                         runPubID,
			PayRunNo:                   runNo,
			PayFrequency:               input.PayFrequency,
			PeriodStart:                string(pStart),
			PeriodEnd:                  string(pEnd),
			PayDate:                    string(payDate),
			Status:                     "calculated",
			GrossCents:                 Cents(totGross),
			EmployeeDeductionsCents:    Cents(totDed),
			NetCents:                   Cents(totNet),
			EmployerContributionsCents: Cents(totEr),
			Items:                      items,
		}
		return nil
	})
	if txErr != nil {
		return PayRunResult{}, txErr
	}
	return out, nil
}

// PostPayRun posts a calculated pay run to the general ledger in one balanced
// journal entry (DR wages + employer payroll taxes, CR statutory liabilities +
// net pay clearing).
func (s *Service) PostPayRun(ctx context.Context, actor *access.Principal, companyID string, payRunPublicID int64, accts PayRunPostingAccounts) (PayRunResult, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return PayRunResult{}, access.ErrInvalidActor
	}
	var out PayRunResult
	txErr := s.app.RunInTransaction(func(txApp core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(txApp, actor, companyID, payrollAuthOptions)
		if err != nil {
			return err
		}
		runRec, err := findCompanyRecordByPublicID(txApp, CollectionPayRuns, tenant.Company.Id, payRunPublicID)
		if err != nil {
			return err
		}
		if runRec.GetString("status") != "calculated" {
			return fmt.Errorf("%w: pay run %d is already %s", ErrDocumentConflict, payRunPublicID, runRec.GetString("status"))
		}
		payDate, err := ParseDateOnly(runRec.GetString("pay_date"))
		if err != nil {
			return fmt.Errorf("%w: invalid pay_date", ErrInvalidDocument)
		}
		if err := enforceCompanyLockDate(tenant.Company, payDate); err != nil {
			return err
		}

		itemRecs, err := payrollRunItems(txApp, runRec)
		if err != nil {
			return err
		}
		if len(itemRecs) == 0 {
			return fmt.Errorf("%w: pay run has no items", ErrInvalidDocument)
		}

		var gross, erPension, erEI, erQPIP, cppLiab, qppLiab, eiLiab, qpipLiab, incTaxLiab, qcTaxLiab, netPay, vacationAccrued int64
		var qhsf, cnesst, wc int64
		var separateWageExpense int64
		var jLines []subledgerJournalLine
		for _, ir := range itemRecs {
			if err := assertPayrollYTD(txApp, runRec, ir, payDate); err != nil {
				return err
			}
			gross += int64(ir.GetFloat("gross_cents"))
			var earnings []PayrollManualEarning
			for _, field := range []string{"manual_earnings", "recurring_earnings"} {
				var snapshot []PayrollManualEarning
				if err := ir.UnmarshalJSONField(field, &snapshot); err != nil {
					return err
				}
				earnings = append(earnings, snapshot...)
			}
			for _, earning := range earnings {
				if earning.BasesOnly || earning.ExpenseAccountID == 0 || earning.AmountCents == 0 {
					continue
				}
				account, err := payrollAccountInTx(txApp, tenant.Company.Id, earning.ExpenseAccountID, "6200")
				if err != nil {
					return err
				}
				separateWageExpense += int64(earning.AmountCents)
				amount := int64(earning.AmountCents)
				jLines = append(jLines, subledgerJournalLine{account: account, debit: max(0, amount), credit: max(0, -amount),
					memo: earning.Name, contact: ir.GetString("contact")})
			}
			recurringLines, err := payrollRecurringJournalLines(txApp, ir)
			if err != nil {
				return err
			}
			jLines = append(jLines, recurringLines...)
			takeLines, err := payrollAccrualTakeLines(txApp, tenant.Company, ir, earnings, accts)
			if err != nil {
				return err
			}
			jLines = append(jLines, takeLines...)
			cEmp := int64(ir.GetFloat("cpp_cents")) + int64(ir.GetFloat("cpp2_cents"))
			cEr := int64(ir.GetFloat("employer_cpp_cents")) + int64(ir.GetFloat("employer_cpp2_cents"))
			qEmp := int64(ir.GetFloat("qpp_cents")) + int64(ir.GetFloat("qpp2_cents"))
			qEr := int64(ir.GetFloat("employer_qpp_cents")) + int64(ir.GetFloat("employer_qpp2_cents"))
			eEmp := int64(ir.GetFloat("ei_cents"))
			eEr := int64(ir.GetFloat("employer_ei_cents"))
			qpEmp := int64(ir.GetFloat("qpip_cents"))
			qpEr := int64(ir.GetFloat("employer_qpip_cents"))

			cppLiab += cEmp + cEr
			qppLiab += qEmp + qEr
			eiLiab += eEmp + eEr
			qpipLiab += qpEmp + qpEr
			incTaxLiab += int64(ir.GetFloat("federal_tax_cents")) + int64(ir.GetFloat("provincial_tax_cents"))
			incTaxLiab += ir.GetInt64("additional_tax_cents")
			vacationAccrued += ir.GetInt64("vacation_accrued_cents")
			qcTaxLiab += int64(ir.GetFloat("quebec_tax_cents"))
			netPay += int64(ir.GetFloat("net_pay_cents"))
			erPension += cEr + qEr
			erEI += eEr
			erQPIP += qpEr
			qhsf += ir.GetInt64("employer_qhsf_cents")
			cnesst += ir.GetInt64("employer_cnesst_cents")
			wc += ir.GetInt64("employer_wc_cents")
		}

		eiExpenseID, qpipExpenseID := accts.EmployerEIExpenseAccountID, accts.EmployerQPIPExpenseAccountID
		if eiExpenseID == 0 {
			eiExpenseID = accts.EmployerTaxExpenseAccountID
		}
		if qpipExpenseID == 0 {
			qpipExpenseID = accts.EmployerTaxExpenseAccountID
		}
		for _, leg := range []struct {
			id, debit, credit int64
			code, memo        string
		}{
			{accts.WagesExpenseAccountID, max(0, gross-separateWageExpense), max(0, separateWageExpense-gross), "6200", "Gross wages"},
			{accts.EmployerTaxExpenseAccountID, erPension, 0, "6210", "Employer CPP/QPP"},
			{eiExpenseID, erEI, 0, "6220", "Employer EI"},
			{qpipExpenseID, erQPIP, 0, "6221", "Employer QPIP"},
			{accts.VacationExpenseAccountID, vacationAccrued, 0, "6230", "Vacation accrued"},
			{0, qhsf, 0, "6240", "QHSF"},
			{0, cnesst, 0, "6250", "CNESST"},
			{0, wc, 0, "6280", "Workers' compensation"},
			{accts.CPPPayableAccountID, 0, cppLiab, "2400", "CPP payable"},
			{accts.QPPPayableAccountID, 0, qppLiab, "2422", "QPP payable"},
			{accts.EIPayableAccountID, 0, eiLiab, "2410", "EI payable"},
			{accts.QPIPPayableAccountID, 0, qpipLiab, "2423", "QPIP payable"},
			{accts.IncomeTaxPayableAccountID, 0, incTaxLiab, "2420", "Income tax payable"},
			{accts.QuebecTaxPayableAccountID, 0, qcTaxLiab, "2421", "Quebec income tax payable"},
			{accts.VacationPayableAccountID, 0, vacationAccrued, "2430", "Vacation payable"},
			{0, 0, qhsf, "2424", "QHSF payable"},
			{0, 0, cnesst, "2425", "CNESST payable"},
			{0, 0, wc, "2426", "Workers' compensation payable"},
		} {
			if leg.debit == 0 && leg.credit == 0 {
				continue
			}
			account, err := payrollAccountInTx(txApp, tenant.Company.Id, leg.id, leg.code)
			if err != nil {
				return err
			}
			jLines = append(jLines, subledgerJournalLine{account: account, debit: leg.debit, credit: leg.credit, memo: leg.memo})
		}
		var clearing *core.Record
		for _, item := range itemRecs {
			net := item.GetInt64("net_pay_cents")
			if net < 0 {
				return fmt.Errorf("%w: employee net pay cannot be negative", ErrInvalidDocument)
			}
			if net == 0 {
				continue
			}
			if clearing == nil {
				clearing, err = payrollAccountInTx(txApp, tenant.Company.Id, accts.NetPayClearingAccountID, "2440")
				if err != nil {
					return err
				}
			}
			jLines = append(jLines, subledgerJournalLine{account: clearing, credit: net, memo: "Net pay", contact: item.GetString("contact")})
		}

		accrualLegs, err := payrollAccrualJournalLines(txApp, itemRecs, accts)
		if err != nil {
			return err
		}
		jLines = append(jLines, accrualLegs...)
		nowUTC := time.Now().UTC()
		jeRec, jePubID, err := postSubledgerJournalInTx(txApp, tenant, payDate, "Pay Run "+runRec.GetString("pay_run_no"), "pay_run", runRec.Id, jLines, nowUTC)
		if err != nil {
			return err
		}
		runRec.Set("status", "posted")
		runRec.Set("journal_entry", jeRec.Id)
		if clearing != nil {
			runRec.Set("net_pay_clearing_account", clearing.Id)
		}
		runRec.Set("posted_at", nowUTC)
		if tenant.Principal.Kind == access.ActorStaff {
			runRec.Set("posted_by_user", tenant.Principal.ActorID)
		}
		if err := txApp.Save(runRec); err != nil {
			return err
		}
		if err := applyPayrollAccruals(txApp, itemRecs, 1); err != nil {
			return err
		}
		if err := writeDocumentAuditRow(txApp, tenant, nowUTC, "pay_run.posted", "pay_run", runRec.Id, map[string]any{
			"pay_run_no":  runRec.GetString("pay_run_no"),
			"gross_cents": gross,
			"net_cents":   netPay,
			"journal_id":  jePubID,
		}); err != nil {
			return err
		}
		out = PayRunResult{
			ID:                         int64(runRec.GetFloat("public_id")),
			PayRunNo:                   runRec.GetString("pay_run_no"),
			PayFrequency:               runRec.GetString("pay_frequency"),
			PeriodStart:                runRec.GetString("period_start"),
			PeriodEnd:                  runRec.GetString("period_end"),
			PayDate:                    runRec.GetString("pay_date"),
			Status:                     "posted",
			GrossCents:                 Cents(gross),
			EmployeeDeductionsCents:    Cents(int64(runRec.GetFloat("employee_deductions_cents"))),
			NetCents:                   Cents(netPay),
			EmployerContributionsCents: Cents(runRec.GetInt64("employer_contributions_cents")),
			JournalEntryID:             jePubID,
		}
		return nil
	})
	if txErr != nil {
		return PayRunResult{}, txErr
	}
	return out, nil
}

// VoidPayRun voids a posted pay run by posting a reversing journal entry.
func (s *Service) VoidPayRun(ctx context.Context, actor *access.Principal, companyID string, payRunPublicID int64) (PayRunResult, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return PayRunResult{}, access.ErrInvalidActor
	}
	var out PayRunResult
	txErr := s.app.RunInTransaction(func(txApp core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(txApp, actor, companyID, payrollAuthOptions)
		if err != nil {
			return err
		}
		runRec, err := findCompanyRecordByPublicID(txApp, CollectionPayRuns, tenant.Company.Id, payRunPublicID)
		if err != nil {
			return err
		}
		if status := runRec.GetString("status"); status != "posted" && status != "paid" {
			return fmt.Errorf("%w: pay run %d cannot be voided in status %q", ErrDocumentConflict, payRunPublicID, runRec.GetString("status"))
		}
		postedCheques, err := txApp.CountRecords(CollectionPayrollCheques, dbx.HashExp{"company": tenant.Company.Id, "pay_run": runRec.Id, "status": "posted"})
		if err != nil {
			return err
		}
		if postedCheques != 0 {
			return fmt.Errorf("%w: void the payroll cheques before voiding the run", ErrDocumentConflict)
		}
		nowUTC := time.Now().UTC()
		jeID := runRec.GetString("journal_entry")
		if jeID == "" {
			return fmt.Errorf("%w: posted payroll run has no journal", ErrDocumentConflict)
		}
		if _, err := voidSubledgerJournalInTx(txApp, tenant, jeID, "Void pay run "+runRec.GetString("pay_run_no"), nowUTC); err != nil {
			return err
		}
		items, err := payrollRunItems(txApp, runRec)
		if err != nil {
			return err
		}
		if err := applyPayrollAccruals(txApp, items, -1); err != nil {
			return err
		}
		runRec.Set("status", "voided")
		runRec.Set("voided_at", nowUTC)
		if err := txApp.Save(runRec); err != nil {
			return err
		}
		if err := writeDocumentAuditRow(txApp, tenant, nowUTC, "pay_run.voided", "pay_run", runRec.Id, map[string]any{
			"pay_run_no": runRec.GetString("pay_run_no"),
		}); err != nil {
			return err
		}
		out = PayRunResult{
			ID:           int64(runRec.GetFloat("public_id")),
			PayRunNo:     runRec.GetString("pay_run_no"),
			PayFrequency: runRec.GetString("pay_frequency"),
			PeriodStart:  runRec.GetString("period_start"),
			PeriodEnd:    runRec.GetString("period_end"),
			PayDate:      runRec.GetString("pay_date"),
			Status:       "voided",
		}
		return nil
	})
	if txErr != nil {
		return PayRunResult{}, txErr
	}
	return out, nil
}
