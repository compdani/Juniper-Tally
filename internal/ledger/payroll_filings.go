package ledger

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/mail"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/payroll"
)

const payrollSlipFilings = "payroll_slip_filings"
const payrollSlipFilingLines = "payroll_slip_filing_lines"

var payrollFilingReadOptions = access.CompanyAuthOptions{
	AllowedAudiences: []access.ActorKind{access.ActorStaff},
	AllSections:      []auth.Section{auth.SectionPayroll},
}

type PayrollFilingSettings struct {
	BusinessNumber          string `json:"business_number"`
	RPAccount               string `json:"rp_account"`
	RQIdentificationNumber  string `json:"rq_identification_number"`
	RQFileNumber            string `json:"rq_file_number"`
	CRARepresentativeID     string `json:"cra_rep_id"`
	ContactName             string `json:"contact_name"`
	ContactPhone            string `json:"contact_phone"`
	ContactEmail            string `json:"contact_email"`
	DentalBenefitsCode      int    `json:"dental_benefits_code"`
	LegalName               string `json:"legal_name"`
	AddressLine1            string `json:"address_line1"`
	AddressLine2            string `json:"address_line2"`
	AddressCity             string `json:"address_city"`
	AddressPostalCode       string `json:"address_postal_code"`
	RemittanceFrequency     string `json:"remittance_frequency"`
	QHSFRateBP              int    `json:"qhsf_rate_bp"`
	CNESSTRateBP            int    `json:"cnesst_rate_bp"`
	StandardAnnualHours     int    `json:"standard_annual_hours"`
	BankedOvertimeLiability bool   `json:"banked_overtime_liability"`
	WSDRFApplicable         bool   `json:"wsdrf_applicable"`
}

func (s *Service) SavePayrollFilingSettings(ctx context.Context, actor *access.Principal, companyID string, i PayrollFilingSettings) error {
	if i.QHSFRateBP < 0 || i.QHSFRateBP > 10000 || i.CNESSTRateBP < 0 || i.CNESSTRateBP > 10000 ||
		i.DentalBenefitsCode < 0 || i.DentalBenefitsCode > 5 || i.StandardAnnualHours < 0 || i.StandardAnnualHours > 8784 {
		return fmt.Errorf("%w: invalid payroll rates or dental code", ErrInvalidDocument)
	}
	if i.ContactEmail != "" {
		address, err := mail.ParseAddress(i.ContactEmail)
		if err != nil || address.Address != i.ContactEmail || len(i.ContactEmail) > 60 {
			return fmt.Errorf("%w: invalid payroll contact email", ErrInvalidDocument)
		}
	}
	if i.ContactPhone != "" {
		area, _, _ := payrollContactPhone(i.ContactPhone)
		if area == "" {
			return fmt.Errorf("%w: invalid payroll contact phone", ErrInvalidDocument)
		}
	}
	return s.app.RunInTransaction(func(app core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(app, actor, companyID, payrollFilingReadOptions)
		if err != nil {
			return err
		}
		for key, value := range map[string]any{
			"payroll_business_number": i.BusinessNumber, "payroll_rp_account": i.RPAccount,
			"payroll_rq_identification_number": i.RQIdentificationNumber, "payroll_rq_file_number": i.RQFileNumber,
			"payroll_cra_rep_id": i.CRARepresentativeID, "payroll_contact_name": i.ContactName,
			"payroll_contact_phone": i.ContactPhone, "payroll_contact_email": i.ContactEmail,
			"payroll_dental_benefits_code": i.DentalBenefitsCode, "payroll_legal_name": i.LegalName,
			"payroll_address_line1": i.AddressLine1, "payroll_address_line2": i.AddressLine2,
			"payroll_address_city": i.AddressCity, "payroll_address_postal_code": i.AddressPostalCode,
			"payroll_remittance_frequency": i.RemittanceFrequency, "qhsf_rate_bp": i.QHSFRateBP,
			"cnesst_rate_bp": i.CNESSTRateBP, "wsdrf_applicable": i.WSDRFApplicable,
			"payroll_standard_annual_hours":     i.StandardAnnualHours,
			"payroll_banked_overtime_liability": i.BankedOvertimeLiability,
		} {
			tenant.Company.Set(key, value)
		}
		if err := app.Save(tenant.Company); err != nil {
			return err
		}
		return writeDocumentAuditRow(app, tenant, time.Now().UTC(), "payroll_settings.saved", "company", companyID, nil)
	})
}

type PayrollSlipRow struct {
	ContactID        int64            `json:"contact_id"`
	Name             string           `json:"name"`
	Province         string           `json:"province"`
	OtherInformation map[string]int64 `json:"other,omitempty"`
	payroll.SlipAmounts
}

type PayrollSlipReport struct {
	Type            string              `json:"type"`
	Year            int                 `json:"year"`
	FinalizedAt     string              `json:"finalized_at,omitempty"`
	WSDRFApplicable bool                `json:"wsdrf_applicable,omitempty"`
	Slips           []PayrollSlipRow    `json:"slips"`
	Totals          payroll.SlipAmounts `json:"totals"`
}

type payrollSlipRow struct {
	PayrollSlipRow
	contactRecordID string
}

func validatePayrollFiling(kind string, year int) error {
	if (kind != "t4" && kind != "rl1") || year < 1900 || year > 9999 {
		return fmt.Errorf("%w: invalid payroll slip type or year", ErrInvalidDocument)
	}
	return nil
}

func findPayrollFiling(app core.App, companyID, kind string, year int) (*core.Record, error) {
	record, err := app.FindFirstRecordByFilter(payrollSlipFilings, "company = {:company} && slip_type = {:type} && year = {:year}",
		dbx.Params{"company": companyID, "type": kind, "year": year})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return record, err
}

func loadPayrollSlipRows(app core.App, companyID, kind string, year int, filing *core.Record) ([]payrollSlipRow, error) {
	if filing != nil {
		items, err := app.FindRecordsByFilter(payrollSlipFilingLines, "company = {:company} && filing = {:filing}", "", 0, 0,
			dbx.Params{"company": companyID, "filing": filing.Id})
		if err != nil {
			return nil, err
		}
		rows := make([]payrollSlipRow, 0, len(items))
		for _, item := range items {
			row := payrollSlipRow{contactRecordID: item.GetString("contact")}
			if err := item.UnmarshalJSONField("data", &row.PayrollSlipRow); err != nil {
				return nil, err
			}
			rows = append(rows, row)
		}
		return rows, nil
	}

	var items []*core.Record
	filter := "pay_run_items.company = {:company} AND r.status IN ('posted', 'paid') AND r.pay_date BETWEEN {:start} AND {:end}"
	if kind == "rl1" {
		filter += " AND pay_run_items.province = 'QC'"
	}
	params := dbx.Params{"company": companyID, "start": fmt.Sprintf("%04d-01-01", year), "end": fmt.Sprintf("%04d-12-31", year)}
	err := app.RecordQuery(CollectionPayRunItems).
		InnerJoin("pay_runs r", dbx.NewExp("r.id = pay_run_items.pay_run AND r.company = pay_run_items.company")).
		Where(dbx.NewExp(filter, params)).OrderBy("r.pay_date", "r.public_id").All(&items)
	if err != nil {
		return nil, err
	}
	byContact := make(map[string]payrollSlipRow)
	for _, item := range items {
		id := item.GetString("contact")
		row := byContact[id]
		row.contactRecordID = id
		row.Province = item.GetString("province")
		a := &row.SlipAmounts
		employment := item.GetInt64("gross_cents") + item.GetInt64("taxable_benefit_cents")
		if kind == "t4" && item.GetBool("indian_act_exempt") {
			a.IndianActEmployment += employment
		} else {
			a.Employment += employment
		}
		a.CPP += item.GetInt64("cpp_cents")
		a.CPP2 += item.GetInt64("cpp2_cents")
		a.QPP += item.GetInt64("qpp_cents")
		a.QPP2 += item.GetInt64("qpp2_cents")
		a.EI += item.GetInt64("ei_cents")
		a.IncomeTax += item.GetInt64("federal_tax_cents") + item.GetInt64("provincial_tax_cents") + item.GetInt64("additional_tax_cents")
		a.QuebecTax += item.GetInt64("quebec_tax_cents")
		a.Insurable += item.GetInt64("insurable_cents")
		a.Pensionable += item.GetInt64("pensionable_cents")
		a.QPIP += item.GetInt64("qpip_cents")
		a.QPIPInsurable += item.GetInt64("qpip_insurable_cents")
		a.EmployerCPP += item.GetInt64("employer_cpp_cents")
		a.EmployerCPP2 += item.GetInt64("employer_cpp2_cents")
		a.EmployerQPP += item.GetInt64("employer_qpp_cents")
		a.EmployerQPP2 += item.GetInt64("employer_qpp2_cents")
		a.EmployerEI += item.GetInt64("employer_ei_cents")
		a.EmployerQPIP += item.GetInt64("employer_qpip_cents")
		a.QHSF += item.GetInt64("employer_qhsf_cents")
		if kind == "t4" {
			if row.OtherInformation == nil {
				row.OtherInformation = make(map[string]int64)
			}
			if err := addPayrollOtherInformation(item, row.OtherInformation); err != nil {
				return nil, err
			}
		}
		byContact[id] = row
	}
	rows := make([]payrollSlipRow, 0, len(byContact))
	for id, row := range byContact {
		contact, err := payrollFilingContact(app, companyID, id)
		if err != nil {
			return nil, err
		}
		row.Name = contact.GetString("display_name")
		row.ContactID = contact.GetInt64("public_id")
		if kind == "t4" {
			profile, err := payrollFilingProfile(app, companyID, id)
			if err != nil {
				return nil, err
			}
			if profile != nil {
				row.Province = profile.GetString("province")
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func payrollFilingContact(app core.App, companyID, id string) (*core.Record, error) {
	return app.FindFirstRecordByFilter(CollectionContacts, "company = {:company} && id = {:id}", dbx.Params{"company": companyID, "id": id})
}

func payrollFilingProfile(app core.App, companyID, contactID string) (*core.Record, error) {
	record, err := app.FindFirstRecordByFilter(CollectionEmployeePayrollProfiles, "company = {:company} && contact = {:contact}",
		dbx.Params{"company": companyID, "contact": contactID})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return record, err
}

func payrollSlipReport(app core.App, company *core.Record, kind string, year int) (PayrollSlipReport, []payrollSlipRow, error) {
	filing, err := findPayrollFiling(app, company.Id, kind, year)
	if err != nil {
		return PayrollSlipReport{}, nil, err
	}
	rows, err := loadPayrollSlipRows(app, company.Id, kind, year, filing)
	if err != nil {
		return PayrollSlipReport{}, nil, err
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Name != rows[j].Name {
			return rows[i].Name < rows[j].Name
		}
		return rows[i].ContactID < rows[j].ContactID
	})
	report := PayrollSlipReport{Type: kind, Year: year, Slips: make([]PayrollSlipRow, 0, len(rows)),
		WSDRFApplicable: kind == "rl1" && company.GetBool("wsdrf_applicable")}
	if filing != nil {
		var summary struct {
			WSDRFApplicable bool `json:"wsdrf_applicable"`
		}
		if err := filing.UnmarshalJSONField("summary", &summary); err != nil {
			return PayrollSlipReport{}, nil, err
		}
		report.FinalizedAt = filing.GetString("finalized_at")
		report.WSDRFApplicable = summary.WSDRFApplicable
	}
	for _, row := range rows {
		report.Slips = append(report.Slips, row.PayrollSlipRow)
		report.Totals.Add(row.SlipAmounts)
	}
	return report, rows, nil
}

func (s *Service) PayrollSlips(ctx context.Context, actor *access.Principal, companyID, kind string, year int) (PayrollSlipReport, error) {
	if err := validatePayrollFiling(kind, year); err != nil {
		return PayrollSlipReport{}, err
	}
	var report PayrollSlipReport
	err := s.app.RunInTransaction(func(app core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(app, actor, companyID, payrollFilingReadOptions)
		if err != nil {
			return err
		}
		report, _, err = payrollSlipReport(app, tenant.Company, kind, year)
		return err
	})
	return report, err
}

func (s *Service) SetPayrollSlipsFinalized(ctx context.Context, actor *access.Principal, companyID, kind string, year int, finalized bool) error {
	if err := validatePayrollFiling(kind, year); err != nil {
		return err
	}
	return s.app.RunInTransaction(func(app core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(app, actor, companyID, payrollFilingReadOptions)
		if err != nil {
			return err
		}
		existing, err := findPayrollFiling(app, companyID, kind, year)
		if err != nil {
			return err
		}
		action := "payroll_slip_filing.finalized"
		now := time.Now().UTC()
		if finalized {
			if existing != nil {
				return fmt.Errorf("%w: payroll slips are already finalized", ErrDocumentConflict)
			}
			report, rows, err := payrollSlipReport(app, tenant.Company, kind, year)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				return fmt.Errorf("%w: there are no payroll slips to finalize", ErrInvalidDocument)
			}
			col, err := app.FindCollectionByNameOrId(payrollSlipFilings)
			if err != nil {
				return err
			}
			existing = core.NewRecord(col)
			existing.Set("company", companyID)
			existing.Set("slip_type", kind)
			existing.Set("year", year)
			existing.Set("finalized_at", now)
			existing.Set("summary", map[string]any{"totals": report.Totals, "wsdrf_applicable": report.WSDRFApplicable})
			if err := app.Save(existing); err != nil {
				return err
			}
			lines, err := app.FindCollectionByNameOrId(payrollSlipFilingLines)
			if err != nil {
				return err
			}
			for _, row := range rows {
				line := core.NewRecord(lines)
				line.Set("company", companyID)
				line.Set("filing", existing.Id)
				line.Set("contact", row.contactRecordID)
				line.Set("data", row.PayrollSlipRow)
				if err := app.Save(line); err != nil {
					return err
				}
			}
		} else {
			if existing == nil {
				return ErrDocumentNotFound
			}
			if err := app.Delete(existing); err != nil {
				return err
			}
			action = "payroll_slip_filing.unlocked"
		}
		return writeDocumentAuditRow(app, tenant, now, action, "payroll_slip_filing", existing.Id, map[string]any{"slip_type": kind, "year": year})
	})
}

func (s *Service) PayrollSlipXML(ctx context.Context, actor *access.Principal, companyID, kind string, year int) ([]byte, error) {
	if err := validatePayrollFiling(kind, year); err != nil {
		return nil, err
	}
	var output []byte
	err := s.app.RunInTransaction(func(app core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(app, actor, companyID, payrollFilingReadOptions)
		if err != nil {
			return err
		}
		report, rows, err := payrollSlipReport(app, tenant.Company, kind, year)
		if err != nil {
			return err
		}
		employer := payrollFilingEmployer(tenant.Company)
		employer.WSDRFApplicable = report.WSDRFApplicable
		slips := make([]payroll.FilingSlip, 0, len(rows))
		for _, row := range rows {
			contact, err := payrollFilingContact(app, companyID, row.contactRecordID)
			if err != nil {
				return err
			}
			profile, err := payrollFilingProfile(app, companyID, contact.Id)
			if err != nil {
				return err
			}
			employee, err := payrollFilingEmployee(app, tenant.Company, contact, profile, row.Province, kind == "t4")
			if err != nil {
				return err
			}
			slips = append(slips, payroll.FilingSlip{Employee: employee, Amounts: row.SlipAmounts, OtherInformation: row.OtherInformation})
		}
		if kind == "t4" {
			output, err = payroll.T4XML(year, employer, slips)
		} else {
			output, err = payroll.RL1XML(year, employer, slips)
		}
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidDocument, err)
		}
		return nil
	})
	return output, err
}

var (
	payrollBNDigits   = regexp.MustCompile(`^[0-9]{9}$`)
	payrollCRAAccount = regexp.MustCompile(`^[0-9]{9}RP[0-9]{4}$`)
	payrollRPAccount  = regexp.MustCompile(`^(RP)?[0-9]{4}$`)
	payrollExtension  = regexp.MustCompile(`(?i)^(.*?)\s*(?:ext\.?|extension|poste|x|#)\s*([0-9]{1,5})$`)
	payrollPhoneChars = regexp.MustCompile(`^[0-9\s().+\-]+$`)
	payrollCRARep     = regexp.MustCompile(`^[A-Z0-9]{1,7}$`)
)

func payrollNormalizeAccount(raw string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' {
			return -1
		}
		return unicode.ToUpper(r)
	}, raw)
}

func payrollComposeAccount(bn, rp string) string {
	bn, rp = payrollNormalizeAccount(bn), payrollNormalizeAccount(rp)
	if payrollRPAccount.MatchString(rp) && len(rp) == 4 {
		rp = "RP" + rp
	}
	if payrollCRAAccount.MatchString(bn) {
		if rp == "" || rp == bn || rp == bn[9:] {
			return bn
		}
		return ""
	}
	if payrollBNDigits.MatchString(bn) {
		if payrollCRAAccount.MatchString(rp) && strings.HasPrefix(rp, bn) {
			return rp
		}
		if payrollRPAccount.MatchString(rp) {
			return bn + rp
		}
	}
	return ""
}

func payrollContactPhone(raw string) (area, number, extension string) {
	raw = strings.TrimSpace(raw)
	if parts := payrollExtension.FindStringSubmatch(raw); parts != nil {
		raw, extension = parts[1], parts[2]
	}
	if !payrollPhoneChars.MatchString(raw) {
		return "", "", ""
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, raw)
	if len(digits) == 11 && digits[0] == '1' {
		digits = digits[1:]
	}
	if len(digits) != 10 {
		return "", "", ""
	}
	return digits[:3], digits[3:6] + "-" + digits[6:], extension
}

func payrollFilingEmployer(company *core.Record) payroll.FilingEmployer {
	name := company.GetString("payroll_legal_name")
	if name == "" {
		name = company.GetString("name")
	}
	area, number, extension := payrollContactPhone(company.GetString("payroll_contact_phone"))
	file := payrollNormalizeAccount(company.GetString("payroll_rq_file_number"))
	if len(file) == 4 {
		file = "RS" + file
	}
	rep := strings.ToUpper(company.GetString("payroll_cra_rep_id"))
	if !payrollCRARep.MatchString(rep) {
		rep = ""
	}
	language := strings.ToUpper(strings.TrimSpace(os.Getenv("CRA_TRANSMITTER_LANGUAGE")))
	if language != "E" && language != "F" {
		language = company.GetString("locale")
	}
	return payroll.FilingEmployer{
		Name: name, CRAAccount: payrollComposeAccount(company.GetString("payroll_business_number"), company.GetString("payroll_rp_account")),
		RQIdentification: payrollNormalizeAccount(company.GetString("payroll_rq_identification_number")), RQFile: file,
		ContactName: company.GetString("payroll_contact_name"), PhoneArea: area, PhoneNumber: number, PhoneExtension: extension,
		Email: company.GetString("payroll_contact_email"), Language: language, WSDRFApplicable: company.GetBool("wsdrf_applicable"),
		RepresentativeID: rep, RQTransmitter: os.Getenv("RQ_TRANSMITTER_NUMBER"), RQPreparer: os.Getenv("RQ_PREPARER_NUMBER"),
		RQSlipType: os.Getenv("RQ_RL1_SLIP_TYPE"),
		Address: payroll.FilingAddress{
			Line1: company.GetString("payroll_address_line1"), Line2: company.GetString("payroll_address_line2"),
			City: company.GetString("payroll_address_city"), Province: company.GetString("address_region"),
			Country: payrollFilingCountry(company.GetString("address_country")), Postal: company.GetString("payroll_address_postal_code"),
		},
	}
}

func payrollFilingEmployee(app core.App, company, contact, profile *core.Record, province string, strictSIN bool) (payroll.FilingEmployee, error) {
	employee := payroll.FilingEmployee{
		FirstName: contact.GetString("first_name"), LastName: contact.GetString("last_name"), Province: province,
		Address: payroll.FilingAddress{
			Line1: contact.GetString("billing_line1"), Line2: contact.GetString("billing_line2"), City: contact.GetString("billing_city"),
			Province: contact.GetString("billing_region"), Country: payrollFilingCountry(contact.GetString("billing_country")),
			Postal: contact.GetString("billing_postal_code"),
		},
	}
	if employee.LastName == "" {
		employee.LastName = contact.GetString("display_name")
	}
	if employee.Province == "" {
		employee.Province = company.GetString("address_region")
	}
	dental := company.GetInt("payroll_dental_benefits_code")
	if profile != nil {
		employee.CPPExempt = profile.GetBool("cpp_exempt")
		employee.EIExempt = profile.GetBool("ei_exempt")
		employee.QPIPExempt = profile.GetBool("qpip_exempt")
		if code := profile.GetInt("dental_benefits_code"); code > 0 {
			dental = code
		}
		sin, err := payroll.DecryptSIN(app.EncryptionEnv(), company.Id, contact.Id, profile.GetString("sin_encrypted"))
		if err == nil {
			sin, err = payroll.NormalizeSIN(sin)
		}
		if err != nil && strictSIN {
			return employee, fmt.Errorf("%w: an employee SIN on file is unreadable or invalid", ErrInvalidDocument)
		}
		employee.SIN = sin
	}
	if dental > 0 {
		employee.DentalCode = strconv.Itoa(dental)
	}
	return employee, nil
}

func payrollFilingCountry(country string) string {
	switch country {
	case "CA":
		return "CAN"
	case "US":
		return "USA"
	case "GB":
		return "GBR"
	default:
		return country
	}
}

func addPayrollOtherInformation(item *core.Record, amounts map[string]int64) error {
	add := func(box string, cents Cents) {
		if box == "" || box == "14" || cents == 0 {
			return
		}
		if item.GetBool("indian_act_exempt") {
			switch box {
			case "20":
				box = "94"
			case "44":
				box = "95"
			}
		}
		amounts[box] += int64(cents)
	}
	var earnings []PayrollManualEarning
	if err := item.UnmarshalJSONField("recurring_earnings", &earnings); err != nil {
		return err
	}
	for _, earning := range earnings {
		add(earning.T4Box, earning.AmountCents)
	}
	for _, field := range []string{"recurring_deductions", "recurring_contributions"} {
		var rows []PayrollRecurringAmount
		if err := item.UnmarshalJSONField(field, &rows); err != nil {
			return err
		}
		for _, row := range rows {
			add(row.T4Box, row.AmountCents)
		}
	}
	return nil
}
