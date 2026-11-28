package ledger

import (
	"context"
	"fmt"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/payroll"
)

func (s *Service) PayrollROE(ctx context.Context, actor *access.Principal, companyID string, contactID int64, lastDay, reason string, exportXML bool) (payroll.ROE, []byte, error) {
	if _, err := ParseDateOnly(lastDay); err != nil || contactID <= 0 {
		return payroll.ROE{}, nil, fmt.Errorf("%w: specify an employee and a valid last day worked", ErrInvalidDocument)
	}
	var report payroll.ROE
	var output []byte
	err := s.app.RunInTransaction(func(app core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(app, actor, companyID, payrollFilingReadOptions)
		if err != nil {
			return err
		}
		contact, err := findCompanyContactByPublicID(app, companyID, contactID)
		if err != nil {
			return err
		}
		if !contact.GetBool("is_employee") {
			return ErrDocumentNotFound
		}
		profile, err := payrollFilingProfile(app, companyID, contact.Id)
		if err != nil {
			return err
		}
		if profile == nil {
			return fmt.Errorf("%w: the employee needs a payroll profile", ErrInvalidDocument)
		}
		var lines []payroll.ROEPeriod
		err = app.DB().NewQuery(`
			SELECT r.period_end AS period_end,
				CASE WHEN i.ytd_basis_hash != '' THEN i.insurable_hours ELSE CAST(i.hours AS REAL) END AS insurable_hours,
				CASE WHEN i.ytd_basis_hash != '' THEN i.roe_insurable_earnings_cents
				     WHEN {:exempt} THEN 0 ELSE i.gross_cents END AS insurable_earnings_cents
			FROM pay_run_items i JOIN pay_runs r ON r.id = i.pay_run AND r.company = i.company
			WHERE i.company = {:company} AND i.contact = {:contact} AND r.status IN ('posted', 'paid')
			ORDER BY r.period_end DESC, r.public_id DESC
		`).Bind(dbx.Params{"company": companyID, "contact": contact.Id, "exempt": profile.GetBool("ei_exempt")}).All(&lines)
		if err != nil {
			return err
		}
		report, err = payroll.BuildROE(profile.GetString("pay_frequency"), contact.GetString("display_name"), profile.GetString("hire_date"), lastDay, reason, lines)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidDocument, err)
		}
		if !exportXML {
			return nil
		}
		if report.FirstDay == "" {
			return fmt.Errorf("%w: set the employee's hire date before exporting the Record of Employment", ErrInvalidDocument)
		}
		employee, err := payrollFilingEmployee(app, tenant.Company, contact, profile, profile.GetString("province"), false)
		if err != nil {
			return err
		}
		display := strings.Fields(contact.GetString("display_name"))
		if len(display) > 0 {
			if employee.FirstName == "" {
				employee.FirstName = strings.Join(display[:len(display)-1], " ")
			}
			if contact.GetString("last_name") == "" {
				employee.LastName = display[len(display)-1]
			}
		}
		language := profile.GetString("document_locale")
		if language == "" {
			language = tenant.Company.GetString("locale")
		}
		employer := payrollFilingEmployer(tenant.Company)
		employer.Language = tenant.Company.GetString("locale")
		output, err = payroll.ROEXML(employer, payroll.ROEEmployee{
			FilingEmployee: employee, Reference: profile.GetString("employee_id"), Occupation: profile.GetString("job_title"), Language: language,
		}, report, "dev")
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidDocument, err)
		}
		return nil
	})
	return report, output, err
}
