package ledger

import (
	"context"
	"fmt"
	"math"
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

var payrollReadOptions = access.CompanyAuthOptions{
	AllowedAudiences: []access.ActorKind{access.ActorStaff},
	AllSections:      []auth.Section{auth.SectionPayroll},
}

// EmployeePayrollProfileInput creates or updates an employee's payroll profile.
// The tax ID is encrypted with AES-256-GCM before storage.
type EmployeePayrollProfileInput struct {
	ContactID                   int64              `json:"contact_id"`
	PayFrequency                string             `json:"pay_frequency"`
	PayType                     string             `json:"pay_type"`
	RateCents                   Cents              `json:"rate_cents"`
	VacationRateBps             int                `json:"vacation_rate_bps"`
	TaxID                       *string            `json:"tax_id,omitempty"`
	Active                      bool               `json:"active"`
	AccrueVacation              bool               `json:"accrue_vacation"`
	DateOfBirth                 string             `json:"date_of_birth,omitempty"`
	OpeningBalancesAsOf         string             `json:"opening_balances_as_of,omitempty"`
	OpeningYTD                  *PayrollYTDAmounts `json:"opening_ytd,omitempty"`
	HireDate                    string             `json:"hire_date"`
	EmployeeReference           string             `json:"employee_id"`
	JobTitle                    string             `json:"job_title"`
	BankedOvertimeEnabled       bool               `json:"banked_overtime_enabled"`
	BankedOvertimeAgreementDate string             `json:"banked_overtime_agreement_date"`
	BankedOvertimeMultiplierBP  *int64             `json:"banked_overtime_multiplier_bp"`
}

// EmployeePayrollProfileResult reports whether a tax ID is stored.
type EmployeePayrollProfileResult struct {
	ID              int64  `json:"id"`
	ContactID       int64  `json:"contact_id"`
	PayFrequency    string `json:"pay_frequency"`
	PayType         string `json:"pay_type"`
	RateCents       Cents  `json:"rate_cents"`
	VacationRateBps int    `json:"vacation_rate_bps"`
	HasTaxID        bool   `json:"has_tax_id"`
	Active          bool   `json:"active"`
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
	PayRunNo          string            `json:"pay_run_no"`
	PayrollScheduleID int64             `json:"payroll_schedule_id,omitempty"`
	PayFrequency      string            `json:"pay_frequency"`
	PeriodStart       string            `json:"period_start"`
	PeriodEnd         string            `json:"period_end"`
	PayDate           string            `json:"pay_date"`
	BankAccountID     int64             `json:"bank_account_id,omitempty"`
	Items             []PayRunLineInput `json:"items"`

	// preserveGenerated tells the calculation not to re-attach stored
	// time_entries-sourced rows: the pull already rebuilt them from current
	// entries and may deliberately be removing them.
	preserveGenerated bool
}

// PayRunItemResult is one employee's calculated pay stub inside a pay run.
type PayRunItemResult struct {
	TaxWithheldCents           Cents                    `json:"tax_withheld_cents"`
	EmployerTaxCents           Cents                    `json:"employer_tax_cents"`
	EmployeeDeductionsCents    Cents                    `json:"employee_deductions_cents"`
	EmployerContributionsCents Cents                    `json:"employer_contributions_cents"`
	ID                         int64                    `json:"id"`
	ContactID                  int64                    `json:"contact_id"`
	Hours                      string                   `json:"hours"`
	RegularPayCents            Cents                    `json:"regular_pay_cents"`
	VacationPayCents           Cents                    `json:"vacation_pay_cents"`
	VacationAccruedCents       Cents                    `json:"vacation_accrued_cents"`
	GrossCents                 Cents                    `json:"gross_cents"`
	NetPayCents                Cents                    `json:"net_pay_cents"`
	ManualEarnings             []PayrollManualEarning   `json:"manual_earnings,omitempty"`
	RecurringEarnings          []PayrollManualEarning   `json:"recurring_earnings,omitempty"`
	RecurringDeductions        []PayrollRecurringAmount `json:"recurring_deductions,omitempty"`
	RecurringContributions     []PayrollRecurringAmount `json:"recurring_contributions,omitempty"`
}

// PayRunResult is the full projection of a pay run and its employee items.
type PayRunResult struct {
	ID                         int64              `json:"id"`
	PayRunNo                   string             `json:"pay_run_no"`
	PayrollScheduleID          int64              `json:"payroll_schedule_id,omitempty"`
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
	WagesExpenseAccountID       int64 `json:"wages_expense_account_id"`
	EmployerTaxExpenseAccountID int64 `json:"employer_tax_expense_account_id"`
	IncomeTaxPayableAccountID   int64 `json:"income_tax_payable_account_id,omitempty"`
	NetPayClearingAccountID     int64 `json:"net_pay_clearing_account_id"`
	VacationExpenseAccountID    int64 `json:"vacation_expense_account_id,omitempty"`
	VacationPayableAccountID    int64 `json:"vacation_payable_account_id,omitempty"`
}

// SaveEmployeePayrollProfile creates or updates one employee's payroll profile,
// encrypting any supplied tax ID at rest and excluding it from the audit.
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
	for _, date := range []string{input.OpeningBalancesAsOf, input.DateOfBirth, input.HireDate, input.BankedOvertimeAgreementDate} {
		if date != "" {
			if _, err := ParseDateOnly(date); err != nil {
				return EmployeePayrollProfileResult{}, fmt.Errorf("%w: invalid payroll profile date", ErrInvalidDocument)
			}
		}
	}
	if input.BankedOvertimeMultiplierBP != nil && (*input.BankedOvertimeMultiplierBP <= 0 || *input.BankedOvertimeMultiplierBP > 100000) {
		return EmployeePayrollProfileResult{}, fmt.Errorf("%w: invalid banked overtime multiplier", ErrInvalidDocument)
	}

	if input.OpeningYTD != nil {
		if input.OpeningBalancesAsOf == "" {
			return EmployeePayrollProfileResult{}, fmt.Errorf("%w: an opening balance date is required", ErrInvalidDocument)
		}
		for _, field := range payrollOpeningFields(input.OpeningYTD) {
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
		isNewProfile := existing == nil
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

		rec.Set("pay_frequency", input.PayFrequency)
		rec.Set("pay_type", input.PayType)
		rec.Set("rate_cents", int64(input.RateCents))
		rec.Set("vacation_rate_bps", input.VacationRateBps)
		rec.Set("is_active", input.Active)
		rec.Set("accrue_vacation", input.AccrueVacation)
		rec.Set("date_of_birth", input.DateOfBirth)
		rec.Set("hire_date", input.HireDate)
		rec.Set("employee_id", input.EmployeeReference)
		rec.Set("job_title", input.JobTitle)
		rec.Set("banked_overtime_enabled", input.BankedOvertimeEnabled)
		rec.Set("banked_overtime_agreement_date", input.BankedOvertimeAgreementDate)
		multiplier := ""
		if input.BankedOvertimeMultiplierBP != nil {
			multiplier = strconv.FormatInt(*input.BankedOvertimeMultiplierBP, 10)
		}
		rec.Set("banked_overtime_multiplier_bp", multiplier)
		if input.OpeningYTD != nil {
			rec.Set("opening_balances_as_of", input.OpeningBalancesAsOf)
			for _, field := range payrollOpeningFields(input.OpeningYTD) {
				rec.Set("opening_"+field.name, int64(*field.value))
			}
		}
		if input.TaxID != nil {
			value := strings.TrimSpace(*input.TaxID)
			if len(value) > 128 {
				return fmt.Errorf("%w: employee tax ID is too long", ErrInvalidDocument)
			}
			var encrypted string
			if value != "" {
				encrypted, err = payroll.EncryptTaxID(txApp.EncryptionEnv(), tenant.Company.Id, contactRec.Id, value)
				if err != nil {
					return err
				}
			}
			rec.Set("tax_id_encrypted", encrypted)
		}
		if err := txApp.Save(rec); err != nil {
			return err
		}
		if isNewProfile {
			defaults, err := txApp.FindRecordsByFilter(timeOffPoliciesCollection,
				"company = {:company} && is_active = true && is_default = true", "", 0, 0,
				dbx.Params{"company": tenant.Company.Id})
			if err != nil {
				return err
			}
			for _, policy := range defaults {
				if err := ensureTimeOffPolicyAssigned(txApp, tenant.Company.Id, rec, policy); err != nil {
					return err
				}
			}
		}
		if err := writeDocumentAuditRow(txApp, tenant, time.Now().UTC(), "payroll_profile.saved", "employee_payroll_profile", rec.Id, map[string]any{
			"contact_id":    input.ContactID,
			"pay_frequency": input.PayFrequency,
		}); err != nil {
			return err
		}
		out = EmployeePayrollProfileResult{
			ID:              int64(rec.GetFloat("public_id")),
			ContactID:       input.ContactID,
			PayFrequency:    rec.GetString("pay_frequency"),
			PayType:         rec.GetString("pay_type"),
			RateCents:       Cents(int64(rec.GetFloat("rate_cents"))),
			VacationRateBps: rec.GetInt("vacation_rate_bps"),
			HasTaxID:        rec.GetString("tax_id_encrypted") != "",
			Active:          rec.GetBool("is_active"),
		}
		return nil
	})
	if txErr != nil {
		return EmployeePayrollProfileResult{}, txErr
	}
	return out, nil
}

// CreateAndCalculatePayRun calculates earnings, deductions and take-home pay.
func (s *Service) CreateAndCalculatePayRun(ctx context.Context, actor *access.Principal, companyID string, input PayRunInput) (PayRunResult, error) {
	return s.calculatePayRun(ctx, actor, companyID, 0, stripPayRunManualEarningSources(input))
}

func (s *Service) RecalculatePayRun(ctx context.Context, actor *access.Principal, companyID string, id int64, input PayRunInput) (PayRunResult, error) {
	if id <= 0 {
		return PayRunResult{}, ErrInvalidDocument
	}
	return s.calculatePayRun(ctx, actor, companyID, id, stripPayRunManualEarningSources(input))
}

func (s *Service) calculatePayRun(ctx context.Context, actor *access.Principal, companyID string, existingID int64, input PayRunInput) (PayRunResult, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return PayRunResult{}, access.ErrInvalidActor
	}
	var out PayRunResult
	txErr := s.app.RunInTransaction(func(txApp core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(txApp, actor, companyID, payrollAuthOptions)
		if err != nil {
			return err
		}
		return s.calculatePayRunInTx(txApp, tenant, existingID, input, &out)
	})
	if txErr != nil {
		return PayRunResult{}, txErr
	}
	return out, nil
}

// calculatePayRunInTx is the transaction-scoped calculation shared by the
// public create/recalculate commands and PullTimeEntriesIntoPayRun. The caller
// already authorized the tenant. out receives the projection on success.
func (s *Service) calculatePayRunInTx(txApp core.App, tenant *access.AuthorizedTenant, existingID int64, input PayRunInput, out *PayRunResult) error {
	periods := payroll.PayPeriodsForFrequency(input.PayFrequency)
	if periods == 0 {
		return fmt.Errorf("%w: unsupported pay_frequency %q", ErrInvalidDocument, input.PayFrequency)
	}
	pStart, err := ParseDateOnly(strings.TrimSpace(input.PeriodStart))
	if err != nil {
		return fmt.Errorf("%w: invalid period_start", ErrInvalidDocument)
	}
	pEnd, err := ParseDateOnly(strings.TrimSpace(input.PeriodEnd))
	if err != nil || string(pEnd) < string(pStart) {
		return fmt.Errorf("%w: period_end must be on or after period_start", ErrInvalidDocument)
	}
	payDate, err := ParseDateOnly(strings.TrimSpace(input.PayDate))
	if err != nil {
		return fmt.Errorf("%w: invalid pay_date", ErrInvalidDocument)
	}
	if len(input.Items) == 0 {
		return fmt.Errorf("%w: pay run requires at least one employee line", ErrInvalidDocument)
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
		if !input.preserveGenerated {
			input.Items = mergePulledManualEarnings(txApp, oldItems, input.Items)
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
	if input.PayrollScheduleID > 0 {
		schedule, err := findCompanyRecordByPublicID(txApp, CollectionPayrollSchedules, tenant.Company.Id, input.PayrollScheduleID)
		if err != nil {
			return err
		}
		runRec.Set("payroll_schedule", schedule.Id)
	} else if existingID == 0 {
		runRec.Set("payroll_schedule", "")
	}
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

	// An employee dropped from the run gives their pulled time back, or no run
	// could ever pay it.
	if existingID != 0 {
		kept := make(map[int64]bool, len(input.Items))
		for _, line := range input.Items {
			kept[line.ContactID] = true
		}
		stamped, err := txApp.FindRecordsByFilter(CollectionTimeEntries, "company = {:company} && pay_run = {:run}", "", 0, 0,
			dbx.Params{"company": tenant.Company.Id, "run": runRec.Id})
		if err != nil {
			return err
		}
		for _, entry := range stamped {
			if kept[lookupRecordPublicID(txApp, CollectionContacts, entry.GetString("contact"))] {
				continue
			}
			entry.Set("pay_run", "")
			if err := txApp.Save(entry); err != nil {
				return err
			}
		}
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
					// Laravel CalculatePayRun treats a blank hours field as zero
					// regular pay; the time-entry pull fills it after the run exists.
					regular = 0
					break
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
		gross, taxable := payrollEarningsBases(regular+vacPay, allEarnings)
		ytd, err := payrollYTD(txApp, runRec, prof)
		if err != nil {
			return err
		}

		tax, err := s.taxCalculator.Calculate(payroll.TaxInput{
			PayDate: string(payDate), PayPeriodsPerYear: periods, GrossCents: gross,
			TaxableCents: max(0, taxable-extras.PreTax), YTD: ytd.PayrollYTDAmounts,
		})
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidDocument, err)
		}
		if tax.WithheldCents < 0 || tax.EmployerCents < 0 || gross < 0 || extras.Voluntary > gross ||
			tax.WithheldCents > gross-extras.Voluntary {
			return fmt.Errorf("%w: payroll deductions exceed earnings or tax is invalid", ErrInvalidDocument)
		}
		deductions := extras.Voluntary + tax.WithheldCents
		net := gross - deductions
		employer := extras.EmployerCost + tax.EmployerCents
		itemPubID, err := NextSequence(txApp, "pay_run_items.public_id")
		if err != nil {
			return err
		}
		ir := core.NewRecord(itemCol)
		ir.Set("public_id", itemPubID)
		ir.Set("company", tenant.Company.Id)
		ir.Set("pay_run", runRec.Id)
		ir.Set("contact", contactRec.Id)
		ir.Set("effective_hourly_rate_cents", payrollHourlyRate(tenant.Company, prof))
		ir.Set("manual_earnings", earnings)
		ir.Set("recurring_earnings", recurringEarnings)
		ir.Set("recurring_deductions", extras.Deductions)
		ir.Set("recurring_contributions", extras.Contributions)
		var hoursWorked float64
		if hoursStr != "" {
			hoursWorked, err = strconv.ParseFloat(hoursStr, 64)
			if err != nil || hoursWorked < 0 || hoursWorked > 744 || math.IsNaN(hoursWorked) {
				return fmt.Errorf("%w: invalid pay period hours", ErrInvalidDocument)
			}
			ir.Set("hours", hoursStr)
		}
		ir.Set("regular_pay_cents", regular)
		ir.Set("vacation_pay_cents", vacPay)
		ir.Set("vacation_accrued_cents", vacationAccrued)
		ir.Set("ytd_basis_hash", ytd.fingerprint())
		ir.Set("gross_cents", gross)
		ir.Set("tax_withheld_cents", tax.WithheldCents)
		ir.Set("employer_tax_cents", tax.EmployerCents)
		ir.Set("employee_deductions_cents", deductions)
		ir.Set("employer_contributions_cents", employer)
		ir.Set("net_pay_cents", net)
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

		totGross += gross
		totDed += deductions
		totNet += net
		totEr += employer
		items = append(items, PayRunItemResult{
			TaxWithheldCents:           Cents(tax.WithheldCents),
			EmployerTaxCents:           Cents(tax.EmployerCents),
			EmployeeDeductionsCents:    Cents(deductions),
			EmployerContributionsCents: Cents(employer),
			ID:                         itemPubID,
			ContactID:                  line.ContactID,
			Hours:                      hoursStr,
			RegularPayCents:            Cents(regular),
			VacationPayCents:           Cents(vacPay),
			VacationAccruedCents:       Cents(vacationAccrued),
			GrossCents:                 Cents(gross),
			NetPayCents:                Cents(net),
			ManualEarnings:             earnings,
			RecurringEarnings:          recurringEarnings,
			RecurringDeductions:        extras.Deductions,
			RecurringContributions:     extras.Contributions,
		})
	}

	runRec.Set("gross_cents", totGross)
	runRec.Set("employee_deductions_cents", totDed)
	runRec.Set("net_cents", totNet)
	runRec.Set("employer_contributions_cents", totEr)
	if err := txApp.Save(runRec); err != nil {
		return err
	}

	*out = PayRunResult{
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
		PayrollScheduleID:          lookupRecordPublicID(txApp, CollectionPayrollSchedules, runRec.GetString("payroll_schedule")),
		Items:                      items,
	}
	return nil
}

// mergePulledManualEarnings re-attaches generated manual earnings to a plain
// recalculate payload. The staff form and API cannot claim ownership of a
// generated row, so without this a recalculation would silently drop pulled
// overtime/leave. A pull payload already carries its own source rows and is
// left untouched.
func mergePulledManualEarnings(txApp core.App, items []*core.Record, lines []PayRunLineInput) []PayRunLineInput {
	byContact := map[int64]int{}
	for i := range lines {
		byContact[lines[i].ContactID] = i
	}
	for _, item := range items {
		contactID := lookupRecordPublicID(txApp, access.CollectionContacts, item.GetString("contact"))
		index, ok := byContact[contactID]
		if !ok {
			continue
		}
		alreadyOwned := false
		for _, earning := range lines[index].ManualEarnings {
			if earning.Source == PullTimeEntriesSource {
				alreadyOwned = true
				break
			}
		}
		if alreadyOwned {
			continue
		}
		var stored []PayrollManualEarning
		if err := item.UnmarshalJSONField("manual_earnings", &stored); err != nil {
			continue
		}
		for _, earning := range stored {
			if earning.Source != PullTimeEntriesSource {
				continue
			}
			restored := earning.PayrollManualEarningInput
			restored.Source = PullTimeEntriesSource
			lines[index].ManualEarnings = append(lines[index].ManualEarnings, restored)
		}
	}
	return lines
}

func stripPayRunManualEarningSources(input PayRunInput) PayRunInput {
	for i := range input.Items {
		for j := range input.Items[i].ManualEarnings {
			input.Items[i].ManualEarnings[j].Source = ""
		}
	}
	return input
}

// PostPayRun posts a calculated pay run to the general ledger in one balanced
// journal entry for wages, deductions, contributions and net pay clearing.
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

		var gross, employerTax, taxWithheld, netPay, vacationAccrued int64
		var separateWageExpense int64
		var jLines []subledgerJournalLine
		for _, ir := range itemRecs {
			if err := assertPayrollYTD(txApp, runRec, ir); err != nil {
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
			taxWithheld += ir.GetInt64("tax_withheld_cents")
			employerTax += ir.GetInt64("employer_tax_cents")
			vacationAccrued += ir.GetInt64("vacation_accrued_cents")
			netPay += ir.GetInt64("net_pay_cents")
		}

		for _, leg := range []struct {
			id, debit, credit int64
			code, memo        string
		}{
			{accts.WagesExpenseAccountID, max(0, gross-separateWageExpense), max(0, separateWageExpense-gross), "6200", "Gross wages"},
			{accts.VacationExpenseAccountID, vacationAccrued, 0, "6230", "Vacation accrued"},
			{accts.EmployerTaxExpenseAccountID, employerTax, 0, "6210", "Employer payroll tax"},
			{accts.IncomeTaxPayableAccountID, 0, taxWithheld + employerTax, "2420", "Payroll tax payable"},
			{accts.VacationPayableAccountID, 0, vacationAccrued, "2430", "Vacation payable"},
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
		// Laravel's PayRunPoster::void releases every time entry the run
		// consumed so the hours can be pulled into a replacement run.
		if _, err := txApp.DB().NewQuery(
			"UPDATE time_entries SET pay_run = '' WHERE company = {:company} AND pay_run = {:run}",
		).Bind(dbx.Params{"company": tenant.Company.Id, "run": runRec.Id}).Execute(); err != nil {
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
