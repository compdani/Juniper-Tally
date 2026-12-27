package maintenance

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/mail"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/jobs"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/reporting"
	"github.com/compdani/lineledger/internal/salesmail"
)

// sendPayStatement emails one employee their pay statement as a PDF. The
// message itself carries no figures. Everything is read again here, so a run
// voided since it was queued, or an employee who was removed, gets nothing.
func (s *Service) sendPayStatement(ctx context.Context, lease *jobs.Lease) error {
	work := lease.Work()
	var payload ledger.PayStatementMail
	if err := json.Unmarshal(work.Payload, &payload); err != nil || payload.ItemID <= 0 {
		return jobs.ErrPermanent
	}
	company, err := s.app.FindRecordById(auth.CollectionCompanies, work.CompanyID)
	if errors.Is(err, sql.ErrNoRows) {
		return jobs.ErrCancelled
	}
	if err != nil {
		return err
	}
	if !auth.IsCompanyActive(company) {
		return jobs.ErrCancelled
	}
	if enabled, err := access.SectionEnabled(s.app, company, auth.SectionPayroll); err != nil {
		return err
	} else if !enabled {
		return jobs.ErrCancelled
	}
	stub, employee, err := ledger.PostedPayStatement(s.app, company.Id, payload.ItemID)
	if errors.Is(err, ledger.ErrDocumentNotFound) || errors.Is(err, sql.ErrNoRows) {
		return jobs.ErrCancelled
	}
	if err != nil {
		return err
	}
	address, err := mail.ParseAddress(strings.TrimSpace(employee.GetString("email")))
	if err != nil {
		return jobs.ErrCancelled
	}
	document, filename := reporting.EmployeePayStubDocument(s.app, company, stub)
	var pdf bytes.Buffer
	if err := reporting.PrintDocumentPDF(&pdf, document); err != nil {
		return err
	}
	brand := salesmail.Brand(company)
	payDate := stub.PayDate
	if parsed, err := time.Parse(time.DateOnly, payDate); err == nil {
		payDate = parsed.Format("January 2, 2006")
	}
	text := "Hello " + employee.GetString("display_name") + ",\n\n" +
		"Your pay statement from " + brand + " for " + payDate + " is attached."
	if contact := strings.TrimSpace(company.GetString("payroll_contact_name")); contact != "" {
		text += "\n\nQuestions about your pay? Contact " + contact + "."
	}
	err = s.deliverMail(ctx, lease, mailDelivery{
		To: []string{address.Address}, Subject: "Your pay statement for " + payDate, Text: text,
		SenderName: brand, ReplyTo: strings.TrimSpace(company.GetString("payroll_contact_email")),
		Attachments: []mailAttachment{{name: filename + ".pdf", mimeType: "application/pdf", data: pdf.Bytes()}},
	}, nil)
	if err != nil {
		return err
	}
	// The message is out. Failing now would only send it again.
	if _, err := s.app.DB().NewQuery(`UPDATE pay_run_items SET statement_emailed_at = {:at} WHERE company = {:company} AND public_id = {:item}`).
		Bind(dbx.Params{"at": types.NowDateTime().String(), "company": company.Id, "item": payload.ItemID}).Execute(); err != nil {
		s.app.Logger().Warn("record emailed pay statement", "item", payload.ItemID, "error", err)
	}
	return nil
}
