package maintenance

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"github.com/compdani/lineledger/internal/jobs"
)

type invoiceMailData struct {
	CompanyName string `db:"company_name"`
	Slug        string `db:"slug"`
	Currency    string `db:"currency"`
	Number      string `db:"invoice_no"`
	DueDate     string `db:"due_date"`
	Balance     int64  `db:"balance"`
	Recipient   string `db:"email"`
	Subject     string `db:"subject"`
	Body        string `db:"body"`
}

const invoiceMailJoin = `
	FROM invoices i
	JOIN companies c ON c.id = i.company AND c.active = 1 AND c.deleted_at = ''
	JOIN contacts contact ON contact.id = i.contact AND contact.company = i.company
		AND contact.deleted_at = '' AND trim(contact.email) != ''
`
const invoiceMailColumns = `c.name AS company_name, c.slug, COALESCE(NULLIF(i.currency_code, ''), c.currency_code) AS currency,
	i.invoice_no, i.due_date, i.total_cents - i.amount_paid_cents - i.reconciled_cents AS balance, trim(contact.email) AS email`

func (s *Service) sendReminder(ctx context.Context, lease *jobs.Lease) error {
	work := lease.Work()
	var payload ReminderEmail
	if err := json.Unmarshal(work.Payload, &payload); err != nil || payload.InvoiceID == "" || payload.TierID == "" {
		return jobs.ErrPermanent
	}
	message, eligible, err := s.reminderMessage(ctx, work.CompanyID, payload)
	if err != nil || !eligible {
		return err
	}
	return s.sendMail(ctx, lease, message)
}

func (s *Service) reminderMessage(ctx context.Context, company string, payload ReminderEmail) (Alert, bool, error) {
	var invoice invoiceMailData
	query := `SELECT ` + invoiceMailColumns + `, t.subject, t.body` + invoiceMailJoin + `
		JOIN reminder_tiers t ON t.id = {:tier} AND t.company = i.company AND t.is_active = 1
		WHERE i.company = {:company} AND i.id = {:invoice} AND i.deleted_at = ''
			AND i.reminders_muted = 0
			AND i.status IN ('posted', 'partial') AND i.total_cents > i.amount_paid_cents + i.reconciled_cents
	`
	// The scheduled path requires consent; a human-initiated "send now" passes
	// BypassOptIn and skips only this clause, leaving every other guard.
	if !payload.BypassOptIn {
		query += ` AND contact.reminder_emails_enabled = 1`
	}
	err := s.app.DB().NewQuery(query).WithContext(ctx).Bind(dbx.Params{"company": company, "invoice": payload.InvoiceID, "tier": payload.TierID}).One(&invoice)
	if errors.Is(err, sql.ErrNoRows) {
		return Alert{}, false, nil
	}
	if err != nil {
		return Alert{}, false, err
	}
	amount := centsForEmail(invoice.Balance) + " " + invoice.Currency
	replace := strings.NewReplacer(":invoice", invoice.Number, ":amount", amount, ":due", invoice.DueDate, ":company", invoice.CompanyName)
	body := replace.Replace(invoice.Body) + "\n\n" +
		fmt.Sprintf("Invoice %s — %s outstanding, due %s.\n%s", invoice.Number, amount, invoice.DueDate, s.customerPortalURL(invoice.Slug))
	return Alert{Recipient: invoice.Recipient, Subject: replace.Replace(invoice.Subject), Text: body}, true, nil
}

func (s *Service) sendRecurringInvoice(ctx context.Context, lease *jobs.Lease) error {
	work := lease.Work()
	var payload InvoiceEmail
	if err := json.Unmarshal(work.Payload, &payload); err != nil || payload.InvoiceID <= 0 {
		return jobs.ErrPermanent
	}
	var invoice invoiceMailData
	err := s.app.DB().NewQuery(`SELECT ` + invoiceMailColumns + invoiceMailJoin + `
		WHERE i.company = {:company} AND i.public_id = {:invoice} AND i.deleted_at = ''
			AND i.journal_entry != '' AND i.recurring_document != ''
			AND i.status IN ('posted', 'partial', 'paid')
	`).WithContext(ctx).Bind(dbx.Params{"company": work.CompanyID, "invoice": payload.InvoiceID}).One(&invoice)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.sendMail(ctx, lease, Alert{
		Recipient: invoice.Recipient,
		Subject:   fmt.Sprintf("Invoice %s from %s", invoice.Number, invoice.CompanyName),
		Text: fmt.Sprintf("Invoice %s — %s %s outstanding, due %s.\n%s",
			invoice.Number, centsForEmail(invoice.Balance), invoice.Currency, invoice.DueDate, s.customerPortalURL(invoice.Slug)),
	})
}

func (s *Service) customerPortalURL(slug string) string {
	return strings.TrimRight(s.app.Settings().Meta.AppURL, "/") + "/pay/" + url.PathEscape(slug)
}

func centsForEmail(cents int64) string {
	whole := strconv.FormatInt(cents/100, 10)
	for at := len(whole) - 3; at > 0; at -= 3 {
		whole = whole[:at] + "," + whole[at:]
	}
	return fmt.Sprintf("%s.%02d", whole, cents%100)
}
