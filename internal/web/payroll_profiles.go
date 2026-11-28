package web

import (
	"database/sql"
	"errors"
	"net/http"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
)

// Payroll profile projections are read-only. The ledger service owns profile
// writes and SIN encryption; these handlers only expose the non-secret fields
// the staff editor needs, with contact public ids instead of PocketBase ids.

type employeePayrollProfileView struct {
	ID                          int64   `json:"id"`
	ContactID                   int64   `json:"contact_id"`
	Province                    string  `json:"province"`
	PayFrequency                string  `json:"pay_frequency"`
	PayType                     string  `json:"pay_type"`
	RateCents                   int64   `json:"rate_cents"`
	FederalTD1Cents             int64   `json:"federal_td1_cents"`
	ProvincialTD1Cents          int64   `json:"provincial_td1_cents"`
	VacationRateBps             int     `json:"vacation_rate_bps"`
	CPPExempt                   bool    `json:"cpp_exempt"`
	EIExempt                    bool    `json:"ei_exempt"`
	QPIPExempt                  bool    `json:"qpip_exempt"`
	HasSIN                      bool    `json:"has_sin"`
	Active                      bool    `json:"active"`
	AccrueVacation              bool    `json:"accrue_vacation"`
	IncomeTaxExempt             bool    `json:"income_tax_exempt"`
	FederalClaimZero            bool    `json:"federal_claim_zero"`
	ProvincialClaimZero         bool    `json:"provincial_claim_zero"`
	WorkersCompExempt           bool    `json:"workers_comp_exempt"`
	WorkersCompRateBP           *int64  `json:"workers_comp_rate_bp,omitempty"`
	AnnualTaxDeductionsCents    int64   `json:"annual_tax_deductions_cents"`
	AdditionalTaxCents          int64   `json:"additional_tax_cents"`
	DateOfBirth                 string  `json:"date_of_birth,omitempty"`
	HireDate                    string  `json:"hire_date"`
	CPT30ElectionDate           string  `json:"cpt30_election_date,omitempty"`
	EmployeeID                  string  `json:"employee_id"`
	JobTitle                    string  `json:"job_title"`
	DocumentLocale              string  `json:"document_locale"`
	DentalBenefitsCode          int     `json:"dental_benefits_code"`
	DefaultHoursPerPeriod       float64 `json:"default_hours_per_period"`
	IndianActExempt             bool    `json:"indian_act_exempt"`
	BankedOvertimeEnabled       bool    `json:"banked_overtime_enabled"`
	BankedOvertimeAgreementDate string  `json:"banked_overtime_agreement_date"`
	BankedOvertimeMultiplierBP  *int64  `json:"banked_overtime_multiplier_bp,omitempty"`
}

func registerPayrollProfileReadRoutes(r *router.Router[*core.RequestEvent], policy *access.Access, base string) {
	r.GET(base+"/profiles", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionPayroll)
		if err != nil {
			return err
		}
		records, err := e.App.FindRecordsByFilter(ledger.CollectionEmployeePayrollProfiles,
			"company = {:company}", "public_id", 500, 0, dbx.Params{"company": tenant.Company.Id})
		if err != nil {
			return e.InternalServerError("Couldn't load employee payroll profiles.", err)
		}
		items := make([]employeePayrollProfileView, 0, len(records))
		for _, record := range records {
			items = append(items, payrollProfileView(e.App, tenant.Company.Id, record))
		}
		return e.JSON(http.StatusOK, map[string]any{"items": items})
	})

	r.GET(base+"/profiles/{contact}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionPayroll)
		if err != nil {
			return err
		}
		contactID, err := positivePublicID(e.Request.PathValue("contact"))
		if err != nil {
			return e.NotFoundError("The requested employee wasn't found.", nil)
		}
		contact, err := e.App.FindFirstRecordByFilter(ledger.CollectionContacts,
			"company = {:company} && public_id = {:id}",
			dbx.Params{"company": tenant.Company.Id, "id": contactID})
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return e.NotFoundError("The requested employee wasn't found.", nil)
			}
			return e.InternalServerError("Couldn't load the employee.", err)
		}
		record, err := e.App.FindFirstRecordByFilter(ledger.CollectionEmployeePayrollProfiles,
			"company = {:company} && contact = {:contact}",
			dbx.Params{"company": tenant.Company.Id, "contact": contact.Id})
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return e.NotFoundError("The employee doesn't have a payroll profile yet.", nil)
			}
			return e.InternalServerError("Couldn't load the payroll profile.", err)
		}
		return e.JSON(http.StatusOK, payrollProfileView(e.App, tenant.Company.Id, record))
	})
}

func payrollProfileView(app core.App, companyID string, record *core.Record) employeePayrollProfileView {
	view := employeePayrollProfileView{
		ID:                          record.GetInt64("public_id"),
		ContactID:                   payrollContactPublicID(app, companyID, record.GetString("contact")),
		Province:                    record.GetString("province"),
		PayFrequency:                record.GetString("pay_frequency"),
		PayType:                     record.GetString("pay_type"),
		RateCents:                   record.GetInt64("rate_cents"),
		FederalTD1Cents:             record.GetInt64("federal_td1_cents"),
		ProvincialTD1Cents:          record.GetInt64("provincial_td1_cents"),
		VacationRateBps:             record.GetInt("vacation_rate_bps"),
		CPPExempt:                   record.GetBool("cpp_exempt"),
		EIExempt:                    record.GetBool("ei_exempt"),
		QPIPExempt:                  record.GetBool("qpip_exempt"),
		HasSIN:                      record.GetString("sin_encrypted") != "",
		Active:                      record.GetBool("is_active"),
		AccrueVacation:              record.GetBool("accrue_vacation"),
		IncomeTaxExempt:             record.GetBool("income_tax_exempt"),
		FederalClaimZero:            record.GetBool("federal_claim_zero"),
		ProvincialClaimZero:         record.GetBool("provincial_claim_zero"),
		WorkersCompExempt:           record.GetBool("workers_comp_exempt"),
		WorkersCompRateBP:           optionalPayrollInt(record, "workers_comp_rate_bp"),
		AnnualTaxDeductionsCents:    record.GetInt64("annual_tax_deductions_cents"),
		AdditionalTaxCents:          record.GetInt64("additional_tax_cents"),
		DateOfBirth:                 record.GetString("date_of_birth"),
		HireDate:                    record.GetString("hire_date"),
		CPT30ElectionDate:           record.GetString("cpt30_election_date"),
		EmployeeID:                  record.GetString("employee_id"),
		JobTitle:                    record.GetString("job_title"),
		DocumentLocale:              record.GetString("document_locale"),
		DentalBenefitsCode:          record.GetInt("dental_benefits_code"),
		DefaultHoursPerPeriod:       record.GetFloat("default_hours_per_period"),
		IndianActExempt:             record.GetBool("indian_act_exempt"),
		BankedOvertimeEnabled:       record.GetBool("banked_overtime_enabled"),
		BankedOvertimeAgreementDate: record.GetString("banked_overtime_agreement_date"),
		BankedOvertimeMultiplierBP:  optionalPayrollInt(record, "banked_overtime_multiplier_bp"),
	}
	return view
}

func payrollContactPublicID(app core.App, companyID, recordID string) int64 {
	if recordID == "" {
		return 0
	}
	record, err := app.FindRecordById(ledger.CollectionContacts, recordID)
	if err != nil || record == nil || record.GetString("company") != companyID {
		return 0
	}
	return record.GetInt64("public_id")
}

func optionalPayrollInt(record *core.Record, name string) *int64 {
	if record.Get(name) == nil {
		return nil
	}
	value := record.GetInt64(name)
	return &value
}
