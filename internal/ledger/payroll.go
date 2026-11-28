package ledger

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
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
	SIN                string `json:"sin,omitempty"`
	Active             bool   `json:"active"`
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
	ContactID       int64  `json:"contact_id"`
	Hours           string `json:"hours,omitempty"`
	RegularPayCents Cents  `json:"regular_pay_cents,omitempty"`
}

// PayRunInput creates and calculates a pay run for a pay period.
type PayRunInput struct {
	PayRunNo     string            `json:"pay_run_no"`
	PayFrequency string            `json:"pay_frequency"`
	PeriodStart  string            `json:"period_start"`
	PeriodEnd    string            `json:"period_end"`
	PayDate      string            `json:"pay_date"`
	Items        []PayRunLineInput `json:"items"`
}

// PayRunItemResult is one employee's calculated pay stub inside a pay run.
type PayRunItemResult struct {
	ID                 int64  `json:"id"`
	ContactID          int64  `json:"contact_id"`
	Province           string `json:"province"`
	Hours              string `json:"hours"`
	RegularPayCents    Cents  `json:"regular_pay_cents"`
	VacationPayCents   Cents  `json:"vacation_pay_cents"`
	GrossCents         Cents  `json:"gross_cents"`
	CPPCents           Cents  `json:"cpp_cents"`
	CPP2Cents          Cents  `json:"cpp2_cents"`
	QPPCents           Cents  `json:"qpp_cents"`
	QPP2Cents          Cents  `json:"qpp2_cents"`
	EICents            Cents  `json:"ei_cents"`
	QPIPCents          Cents  `json:"qpip_cents"`
	FederalTaxCents    Cents  `json:"federal_tax_cents"`
	ProvincialTaxCents Cents  `json:"provincial_tax_cents"`
	QuebecTaxCents     Cents  `json:"quebec_tax_cents"`
	NetPayCents        Cents  `json:"net_pay_cents"`
	EmployerCPPCents   Cents  `json:"employer_cpp_cents"`
	EmployerCPP2Cents  Cents  `json:"employer_cpp2_cents"`
	EmployerQPPCents   Cents  `json:"employer_qpp_cents"`
	EmployerQPP2Cents  Cents  `json:"employer_qpp2_cents"`
	EmployerEICents    Cents  `json:"employer_ei_cents"`
	EmployerQPIPCents  Cents  `json:"employer_qpip_cents"`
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
	WagesExpenseAccountID       int64 `json:"wages_expense_account_id"`
	EmployerTaxExpenseAccountID int64 `json:"employer_tax_expense_account_id"`
	CPPPayableAccountID         int64 `json:"cpp_payable_account_id,omitempty"`
	QPPPayableAccountID         int64 `json:"qpp_payable_account_id,omitempty"`
	EIPayableAccountID          int64 `json:"ei_payable_account_id,omitempty"`
	QPIPPayableAccountID        int64 `json:"qpip_payable_account_id,omitempty"`
	IncomeTaxPayableAccountID   int64 `json:"income_tax_payable_account_id,omitempty"`
	QuebecTaxPayableAccountID   int64 `json:"quebec_tax_payable_account_id,omitempty"`
	NetPayClearingAccountID     int64 `json:"net_pay_clearing_account_id"`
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
	if input.PayType != "salary" && input.PayType != "hourly" {
		return EmployeePayrollProfileResult{}, fmt.Errorf("%w: pay_type must be salary or hourly", ErrInvalidDocument)
	}
	if input.RateCents < 0 || input.VacationRateBps < 0 || input.VacationRateBps > 2500 {
		return EmployeePayrollProfileResult{}, fmt.Errorf("%w: invalid rate or vacation_rate_bps", ErrInvalidDocument)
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
		if sin := strings.TrimSpace(input.SIN); sin != "" {
			enc, err := encryptSIN(tenant.Company.Id, sin)
			if err != nil {
				return err
			}
			rec.Set("sin_encrypted", enc)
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
		runPubID, err := NextSequence(txApp, "pay_runs.public_id")
		if err != nil {
			return err
		}
		runNo := strings.TrimSpace(input.PayRunNo)
		if runNo == "" {
			seq, err := NextSequence(txApp, "company:"+tenant.Company.Id+":pay_run_no")
			if err != nil {
				return err
			}
			runNo = fmt.Sprintf("PR-%06d", seq)
		}

		runRec := core.NewRecord(runCol)
		runRec.Set("public_id", runPubID)
		runRec.Set("company", tenant.Company.Id)
		runRec.Set("pay_run_no", runNo)
		runRec.Set("pay_frequency", input.PayFrequency)
		runRec.Set("period_start", string(pStart))
		runRec.Set("period_end", string(pEnd))
		runRec.Set("pay_date", string(payDate))
		runRec.Set("status", "calculated")
		if err := txApp.Save(runRec); err != nil {
			if isUniqueConstraintError(err) {
				return fmt.Errorf("%w: pay_run_no %q already exists", ErrDocumentConflict, runNo)
			}
			return err
		}

		yearPrefix := string(payDate)[:4]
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
			if err != nil || prof == nil {
				return fmt.Errorf("%w: employee %d has no payroll profile", ErrInvalidDocument, line.ContactID)
			}

			regular := int64(line.RegularPayCents)
			hoursStr := strings.TrimSpace(line.Hours)
			if regular == 0 {
				rate := Cents(int64(prof.GetFloat("rate_cents")))
				if prof.GetString("pay_type") == "hourly" {
					if hoursStr == "" {
						return fmt.Errorf("%w: hours required for hourly employee %d", ErrInvalidDocument, line.ContactID)
					}
					calc, err := rate.MultiplyDecimal(hoursStr, RoundHalfAwayFromZero)
					if err != nil {
						return fmt.Errorf("%w: invalid hours %q", ErrInvalidDocument, hoursStr)
					}
					regular = int64(calc)
				} else {
					// Annual salary divided by pay periods per year (half-away-from-zero).
					regular = (int64(rate) + int64(periods)/2) / int64(periods)
				}
			}
			vacBps := int64(prof.GetInt("vacation_rate_bps"))
			vacPay := (regular*vacBps + 5000) / 10000
			gross := regular + vacPay

			// Aggregate prior posted YTD totals for this employee in pay_date's calendar year.
			var ytd struct {
				Gross int64 `db:"gross"`
				CPP   int64 `db:"cpp"`
				CPP2  int64 `db:"cpp2"`
				QPP   int64 `db:"qpp"`
				QPP2  int64 `db:"qpp2"`
				EI    int64 `db:"ei"`
				QPIP  int64 `db:"qpip"`
			}
			if err := txApp.DB().NewQuery(`
				SELECT
					COALESCE(SUM(pri.gross_cents), 0) AS gross,
					COALESCE(SUM(pri.cpp_cents), 0) AS cpp,
					COALESCE(SUM(pri.cpp2_cents), 0) AS cpp2,
					COALESCE(SUM(pri.qpp_cents), 0) AS qpp,
					COALESCE(SUM(pri.qpp2_cents), 0) AS qpp2,
					COALESCE(SUM(pri.ei_cents), 0) AS ei,
					COALESCE(SUM(pri.qpip_cents), 0) AS qpip
				FROM ` + CollectionPayRunItems + ` pri
				INNER JOIN ` + CollectionPayRuns + ` pr ON pr.id = pri.pay_run
				WHERE pri.company = {:company}
				  AND pri.contact = {:contact}
				  AND pr.status = 'posted'
				  AND pr.pay_date >= {:y_start}
				  AND pr.pay_date <= {:y_end}
			`).Bind(dbx.Params{
				"company": tenant.Company.Id,
				"contact": contactRec.Id,
				"y_start": yearPrefix + "-01-01",
				"y_end":   yearPrefix + "-12-31",
			}).One(&ytd); err != nil {
				return err
			}

			fedTD1 := int64(prof.GetFloat("federal_td1_cents"))
			if fedTD1 == 0 {
				fedTD1 = -1 // use default statutory BPA
			}
			provTD1 := int64(prof.GetFloat("provincial_td1_cents"))
			if provTD1 == 0 {
				provTD1 = -1
			}
			ytdPensEmp := ytd.CPP
			ytdPens2Emp := ytd.CPP2
			if prof.GetString("province") == "QC" {
				ytdPensEmp = ytd.QPP
				ytdPens2Emp = ytd.QPP2
			}

			calc, err := payroll.CalculatePeriod(payroll.PeriodInput{
				PayDate:               string(payDate),
				Province:              prof.GetString("province"),
				PayPeriodsPerYear:     periods,
				GrossEarningsCents:    gross,
				FederalClaimCents:     fedTD1,
				ProvincialClaimCents:  provTD1,
				YTDPensionableCents:   ytd.Gross,
				YTDCPPEmployeeCents:   ytdPensEmp,
				YTDCPP2EmployeeCents:  ytdPens2Emp,
				YTDEIEmployeeCents:    ytd.EI,
				YTDInsurableCents:     ytd.Gross,
				YTDQPIPEmployeeCents:  ytd.QPIP,
				YTDQPIPInsurableCents: ytd.Gross,
				CPPExempt:             prof.GetBool("cpp_exempt"),
				EIExempt:              prof.GetBool("ei_exempt"),
				QPIPExempt:            prof.GetBool("qpip_exempt"),
			})
			if err != nil {
				return fmt.Errorf("%w: %v", ErrInvalidDocument, err)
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
			if hoursStr != "" {
				ir.Set("hours", hoursStr)
			}
			ir.Set("regular_pay_cents", regular)
			ir.Set("vacation_pay_cents", vacPay)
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
			if err := txApp.Save(ir); err != nil {
				return err
			}

			totGross += calc.GrossCents
			totDed += calc.TotalEmployeeDedCents
			totNet += calc.NetPayCents
			totEr += calc.TotalEmployerContrCents
			items = append(items, PayRunItemResult{
				ID:                 itemPubID,
				ContactID:          line.ContactID,
				Province:           prof.GetString("province"),
				Hours:              hoursStr,
				RegularPayCents:    Cents(regular),
				VacationPayCents:   Cents(vacPay),
				GrossCents:         Cents(calc.GrossCents),
				CPPCents:           Cents(calc.CPPEmployeeCents),
				CPP2Cents:          Cents(calc.CPP2EmployeeCents),
				QPPCents:           Cents(calc.QPPEmployeeCents),
				QPP2Cents:          Cents(calc.QPP2EmployeeCents),
				EICents:            Cents(calc.EIEmployeeCents),
				QPIPCents:          Cents(calc.QPIPEmployeeCents),
				FederalTaxCents:    Cents(calc.FederalTaxCents),
				ProvincialTaxCents: Cents(calc.ProvincialTaxCents),
				QuebecTaxCents:     Cents(calc.QuebecTaxCents),
				NetPayCents:        Cents(calc.NetPayCents),
				EmployerCPPCents:   Cents(calc.CPPEmployerCents),
				EmployerCPP2Cents:  Cents(calc.CPP2EmployerCents),
				EmployerQPPCents:   Cents(calc.QPPEmployerCents),
				EmployerQPP2Cents:  Cents(calc.QPP2EmployerCents),
				EmployerEICents:    Cents(calc.EIEmployerCents),
				EmployerQPIPCents:  Cents(calc.QPIPEmployerCents),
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

		itemRecs, err := txApp.FindRecordsByFilter(CollectionPayRunItems, "company = {:company} && pay_run = {:run}", "public_id", 1000, 0, dbx.Params{"company": tenant.Company.Id, "run": runRec.Id})
		if err != nil || len(itemRecs) == 0 {
			return fmt.Errorf("%w: pay run has no items", ErrInvalidDocument)
		}

		var gross, erTax, cppLiab, qppLiab, eiLiab, qpipLiab, incTaxLiab, qcTaxLiab, netPay int64
		for _, ir := range itemRecs {
			gross += int64(ir.GetFloat("gross_cents"))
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
			qcTaxLiab += int64(ir.GetFloat("quebec_tax_cents"))
			netPay += int64(ir.GetFloat("net_pay_cents"))
			erTax += cEr + qEr + eEr + qpEr
		}

		requireAcc := func(pubID int64, name string) (*core.Record, error) {
			acc, err := findCompanyAccount(txApp, tenant.Company.Id, pubID)
			if err != nil || acc == nil {
				return nil, fmt.Errorf("%w: %s account %d not found", ErrInvalidDocument, name, pubID)
			}
			return acc, nil
		}

		wagesAcc, err := requireAcc(accts.WagesExpenseAccountID, "wages_expense")
		if err != nil {
			return err
		}
		netPayAcc, err := requireAcc(accts.NetPayClearingAccountID, "net_pay_clearing")
		if err != nil {
			return err
		}

		jLines := []subledgerJournalLine{
			{account: wagesAcc, debit: gross, memo: "Gross wages " + runRec.GetString("pay_run_no")},
		}
		if erTax > 0 {
			erAcc, err := requireAcc(accts.EmployerTaxExpenseAccountID, "employer_tax_expense")
			if err != nil {
				return err
			}
			jLines = append(jLines, subledgerJournalLine{account: erAcc, debit: erTax, memo: "Employer payroll taxes"})
		}
		addCredit := func(amt int64, pubID int64, fallbackPubID int64, label string) error {
			if amt <= 0 {
				return nil
			}
			target := pubID
			if target == 0 {
				target = fallbackPubID
			}
			acc, err := requireAcc(target, label)
			if err != nil {
				return err
			}
			jLines = append(jLines, subledgerJournalLine{account: acc, credit: amt, memo: label})
			return nil
		}
		if err := addCredit(cppLiab, accts.CPPPayableAccountID, accts.NetPayClearingAccountID, "CPP payable"); err != nil {
			return err
		}
		if err := addCredit(qppLiab, accts.QPPPayableAccountID, accts.CPPPayableAccountID, "QPP payable"); err != nil {
			return err
		}
		if err := addCredit(eiLiab, accts.EIPayableAccountID, accts.NetPayClearingAccountID, "EI payable"); err != nil {
			return err
		}
		if err := addCredit(qpipLiab, accts.QPIPPayableAccountID, accts.EIPayableAccountID, "QPIP payable"); err != nil {
			return err
		}
		if err := addCredit(incTaxLiab, accts.IncomeTaxPayableAccountID, accts.NetPayClearingAccountID, "Income tax payable"); err != nil {
			return err
		}
		if err := addCredit(qcTaxLiab, accts.QuebecTaxPayableAccountID, accts.IncomeTaxPayableAccountID, "Quebec income tax payable"); err != nil {
			return err
		}
		if netPay > 0 {
			jLines = append(jLines, subledgerJournalLine{account: netPayAcc, credit: netPay, memo: "Net pay clearing"})
		}

		nowUTC := time.Now().UTC()
		jeRec, jePubID, err := postSubledgerJournalInTx(txApp, tenant, payDate, "Pay Run "+runRec.GetString("pay_run_no"), "pay_run", runRec.Id, jLines, nowUTC)
		if err != nil {
			return err
		}
		runRec.Set("status", "posted")
		runRec.Set("journal_entry", jeRec.Id)
		runRec.Set("posted_at", nowUTC)
		if tenant.Principal.Kind == access.ActorStaff {
			runRec.Set("posted_by_user", tenant.Principal.ActorID)
		}
		if err := txApp.Save(runRec); err != nil {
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
			EmployerContributionsCents: Cents(erTax),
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
		if runRec.GetString("status") != "posted" {
			return fmt.Errorf("%w: pay run %d cannot be voided in status %q", ErrDocumentConflict, payRunPublicID, runRec.GetString("status"))
		}
		nowUTC := time.Now().UTC()
		if jeID := runRec.GetString("journal_entry"); jeID != "" {
			if _, err := voidSubledgerJournalInTx(txApp, tenant, jeID, "Void pay run "+runRec.GetString("pay_run_no"), nowUTC); err != nil {
				return err
			}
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

// encryptSIN encrypts a Social Insurance Number using AES-256-GCM bound to the
// company record ID so plaintext SINs are never written to SQLite or logs.
func encryptSIN(companyID, sin string) (string, error) {
	key := sha256.Sum256([]byte("lineledger-sin-v1:" + companyID))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(sin), []byte(companyID))
	return "v1:" + base64.StdEncoding.EncodeToString(sealed), nil
}
