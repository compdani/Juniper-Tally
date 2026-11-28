package maintenance

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/jobs"
	"github.com/compdani/lineledger/internal/ledger"
)

const (
	RecurringKind        = "recurring.generate"
	RecurringCompanyKind = "recurring.generate-for-company"
	InvoiceEmailKind     = "invoice.send"
)

func (s *Service) fanOutRecurring(ctx context.Context, lease *jobs.Lease) error {
	return fanOutCompanies(ctx, lease, RecurringCompanyKind, `
		SELECT c.id FROM companies c WHERE c.active = 1 AND c.deleted_at = ''
		 AND (EXISTS (SELECT 1 FROM recurring_documents d WHERE d.company = c.id AND d.is_active = 1)
		   OR EXISTS (SELECT 1 FROM recurring_journal_entries j WHERE j.company = c.id AND j.is_active = 1))
		ORDER BY c.id
	`)
}

func (s *Service) recurringForCompany(ctx context.Context, lease *jobs.Lease) error {
	window, err := lease.Work().Window()
	if err != nil {
		return err
	}
	companyID := lease.Work().CompanyID
	var problems []error
	for _, table := range []string{"recurring_documents", "recurring_journal_entries"} {
		var ids []string
		err := s.app.DB().NewQuery("SELECT id FROM " + table + " WHERE company = {:company} AND is_active = 1 AND next_run_date != '' ORDER BY id").
			WithContext(ctx).Bind(dbx.Params{"company": companyID}).Column(&ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := ctx.Err(); err != nil {
				return err
			}
			err := lease.TransactionAsWorker(func(tx core.App, actor *access.Principal) error {
				return generateRecurring(ctx, tx, actor, table, id, window.Start)
			})
			if errors.Is(err, access.ErrAccessDenied) {
				return nil
			}
			if errors.Is(err, jobs.ErrLeaseLost) {
				return err
			}
			if err != nil {
				problems = append(problems, err)
			}
		}
	}
	return errors.Join(problems...)
}

type recurringDocumentTemplate struct {
	ContactID       int64                      `json:"contact_id"`
	Memo            string                     `json:"memo"`
	BillType        string                     `json:"bill_type,omitempty"`
	VendorReference string                     `json:"vendor_reference,omitempty"`
	Lines           []ledger.DocumentLineInput `json:"lines"`
}

type recurringJournalTemplate struct {
	Memo  string                      `json:"memo"`
	Lines []ledger.V1JournalLineInput `json:"lines"`
}

type InvoiceEmail struct {
	InvoiceID int64  `json:"invoice_id"`
	Recipient string `json:"recipient"`
}

type occurrence struct {
	id     int64
	post   bool
	period string
}

func generateRecurring(ctx context.Context, tx core.App, actor *access.Principal, table, id string, at time.Time) error {
	company, err := tx.FindRecordById("companies", actor.CompanyID)
	if err != nil {
		return err
	}
	loc := time.UTC
	if zone := company.GetString("timezone"); zone != "" {
		loc, err = time.LoadLocation(zone)
		if err != nil {
			return err
		}
	}
	today := at.In(loc).Format(time.DateOnly)
	template, err := tx.FindRecordById(table, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	next := template.GetString("next_run_date")
	if template.GetString("company") != company.Id || !template.GetBool("is_active") || next == "" || next > today {
		return nil
	}
	var document recurringDocumentTemplate
	var journal recurringJournalTemplate
	var accounts []int64
	var recipient string
	if table == "recurring_documents" {
		if err := readRecurringTemplate(template, &document); err != nil {
			return err
		}
		for _, line := range document.Lines {
			accounts = append(accounts, line.AccountID)
		}
		contact, err := findRecurringReference(tx, "contacts", company.Id, document.ContactID)
		if errors.Is(err, sql.ErrNoRows) {
			return pauseRecurring(tx, template, "The linked contact no longer exists.")
		}
		if err != nil {
			return err
		}
		recipient = strings.TrimSpace(contact.GetString("email"))
	} else {
		if err := readRecurringTemplate(template, &journal); err != nil {
			return err
		}
		if len(journal.Lines) == 0 {
			return pauseRecurring(tx, template, "The schedule has no lines.")
		}
		for _, line := range journal.Lines {
			accounts = append(accounts, line.AccountID)
		}
	}
	seen := make(map[int64]bool, len(accounts))
	for _, account := range accounts {
		if seen[account] {
			continue
		}
		seen[account] = true
		_, err := findRecurringReference(tx, "accounts", company.Id, account)
		if errors.Is(err, sql.ErrNoRows) {
			return pauseRecurring(tx, template, "A line account no longer exists.")
		}
		if err != nil {
			return err
		}
	}
	termID, err := recurringTermID(tx, company.Id, template.GetString("terms"))
	if err != nil {
		return err
	}
	svc := ledger.NewService(tx, nil)
	var mostRecent occurrence
	for i := 0; i < 60 && next != "" && next <= today; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		date, err := time.Parse(time.DateOnly, next)
		if err != nil {
			return err
		}
		if recurringEnded(template, next, template.GetInt64("occurrences_generated")) {
			template.Set("is_active", false)
			template.Set("next_run_date", "")
			break
		}
		alreadyGenerated, err := hasRecurringOccurrence(tx, template, next)
		if err != nil {
			return err
		}
		if !alreadyGenerated {
			if table == "recurring_documents" {
				mostRecent, err = generateRecurringDocument(ctx, tx, svc, actor, template, date, termID, document)
			} else {
				err = generateRecurringJournal(ctx, tx, svc, actor, template, next, journal)
				var fields *ledger.V1FieldErrors
				if errors.As(err, &fields) {
					return pauseRecurring(tx, template, firstJournalIssue(fields))
				}
			}
			if err != nil {
				return err
			}
			if err := saveRecurringOccurrence(tx, template, next); err != nil {
				return err
			}
		}
		after, err := nextRecurringDate(template, date)
		if err != nil {
			return err
		}
		next = after.Format(time.DateOnly)
		count := template.GetInt64("occurrences_generated")
		if !alreadyGenerated {
			count++
		}
		if recurringEnded(template, next, count) {
			template.Set("is_active", false)
			next = ""
		}
		template.Set("next_run_date", next)
		if !alreadyGenerated {
			template.Set("last_generated_at", time.Now().UTC())
			template.Set("occurrences_generated", count)
		}
	}
	if err := tx.Save(template); err != nil {
		return err
	}
	if template.GetString("automation_mode") == "post_and_email" && mostRecent.post && recipient != "" {
		_, err := jobs.Enqueue(tx, jobs.Outbox, jobs.Intent{
			CompanyID: company.Id, Kind: InvoiceEmailKind,
			DedupeKey: "recurring-invoice:" + template.Id + ":" + mostRecent.period,
			Payload:   InvoiceEmail{InvoiceID: mostRecent.id, Recipient: recipient},
		})
		return err
	}
	return nil
}

func readRecurringTemplate(record *core.Record, target any) error {
	dec := json.NewDecoder(strings.NewReader(record.GetString("template")))
	dec.DisallowUnknownFields()
	return dec.Decode(target)
}

func pauseRecurring(tx core.App, record *core.Record, reason string) error {
	record.Set("is_active", false)
	record.Set("paused_reason", reason)
	return tx.Save(record)
}

func findRecurringReference(tx core.App, table, company string, id int64) (*core.Record, error) {
	return tx.FindFirstRecordByFilter(table, "company = {:company} && public_id = {:id} && deleted_at = ''",
		dbx.Params{"company": company, "id": id})
}

func recurringTermID(tx core.App, company, termID string) (int64, error) {
	if termID == "" {
		return 0, nil
	}
	rec, err := tx.FindRecordById("payment_terms", termID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if rec.GetString("company") != company {
		return 0, errors.New("invalid recurring document terms")
	}
	return rec.GetInt64("public_id"), nil
}

func generateRecurringDocument(ctx context.Context, tx core.App, svc *ledger.Service, actor *access.Principal, template *core.Record, date time.Time, terms int64, input recurringDocumentTemplate) (occurrence, error) {
	on := date.Format(time.DateOnly)
	if template.GetString("document_kind") == "invoice" {
		invoice, err := svc.SaveInvoice(ctx, actor, actor.CompanyID, ledger.InvoiceInput{
			ContactID: input.ContactID, InvoiceDate: on, TermsID: terms, Memo: input.Memo, Lines: input.Lines,
		})
		if err != nil {
			return occurrence{}, err
		}
		if err := setRecurringLink(tx, actor.CompanyID, "invoices", invoice.ID, "recurring_document", template.Id); err != nil {
			return occurrence{}, err
		}
		result := occurrence{id: invoice.ID, period: on}
		if template.GetString("automation_mode") != "draft" {
			posted, err := svc.PostInvoice(ctx, actor, actor.CompanyID, invoice.ID)
			if err != nil && !errors.Is(err, ledger.ErrPeriodLocked) {
				return occurrence{}, err
			}
			result.post = err == nil && posted.JournalEntryID > 0
		}
		return result, nil
	}
	bill, err := svc.SaveBill(ctx, actor, actor.CompanyID, ledger.BillInput{
		ContactID: input.ContactID, BillType: input.BillType, VendorReference: input.VendorReference,
		BillDate: on, TermsID: terms, Memo: input.Memo, Lines: input.Lines,
	})
	if err != nil {
		return occurrence{}, err
	}
	return occurrence{}, setRecurringLink(tx, actor.CompanyID, "bills", bill.ID, "recurring_document", template.Id)
}

func generateRecurringJournal(ctx context.Context, tx core.App, svc *ledger.Service, actor *access.Principal, template *core.Record, on string, input recurringJournalTemplate) error {
	draft, err := svc.V1CreateJournalEntry(ctx, actor, actor.CompanyID, ledger.V1JournalSaveInput{
		EntryDate: on, Memo: input.Memo, Lines: input.Lines,
	})
	if err != nil {
		return err
	}
	return setRecurringLink(tx, actor.CompanyID, "journal_entries", draft.EntryID, "recurring_journal_entry", template.Id)
}

func setRecurringLink(tx core.App, company, table string, id int64, field, template string) error {
	rec, err := tx.FindFirstRecordByFilter(table, "company = {:company} && public_id = {:id}",
		dbx.Params{"company": company, "id": id})
	if err != nil {
		return err
	}
	rec.Set(field, template)
	return tx.Save(rec)
}

func recurringEnded(record *core.Record, next string, occurrences int64) bool {
	switch record.GetString("end_type") {
	case "on_date":
		return record.GetString("end_date") != "" && next > record.GetString("end_date")
	case "after_occurrences":
		maxCount := record.GetInt64("max_occurrences")
		return maxCount > 0 && occurrences >= maxCount
	}
	return false
}

// FirstRecurringDate anchors month-end schedules in the start month.
func FirstRecurringDate(template *core.Record) (time.Time, error) {
	start, err := time.Parse(time.DateOnly, template.GetString("start_date"))
	if err != nil || template.GetString("frequency") == "weekly" || template.GetString("day_anchor") == "day_of_month" {
		return start, err
	}
	return recurringMonthDate(template, start.Year(), start.Month())
}

func nextRecurringDate(template *core.Record, from time.Time) (time.Time, error) {
	var months int
	switch template.GetString("frequency") {
	case "weekly":
		return from.AddDate(0, 0, 7), nil
	case "monthly":
		months = 1
	case "quarterly":
		months = 3
	case "semi_annual":
		months = 6
	case "annual":
		months = 12
	default:
		return time.Time{}, fmt.Errorf("unsupported recurring frequency")
	}
	return recurringMonthDate(template, from.Year(), from.Month()+time.Month(months))
}

func recurringMonthDate(template *core.Record, year int, month time.Month) (time.Time, error) {
	begin := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	last := begin.AddDate(0, 1, -1)
	switch template.GetString("day_anchor") {
	case "last_day":
		return last, nil
	case "last_business_day":
		for last.Weekday() == time.Saturday || last.Weekday() == time.Sunday {
			last = last.AddDate(0, 0, -1)
		}
		return last, nil
	}
	day := template.GetInt("day_of_month")
	if day == 0 {
		start, err := time.Parse(time.DateOnly, template.GetString("start_date"))
		if err != nil {
			return time.Time{}, err
		}
		day = start.Day()
	}
	return begin.AddDate(0, 0, min(day, last.Day())-1), nil
}

func firstJournalIssue(fields *ledger.V1FieldErrors) string {
	for _, key := range slices.Sorted(maps.Keys(fields.Fields)) {
		if messages := fields.Fields[key]; len(messages) > 0 {
			runes := []rune(messages[0])
			return string(runes[:min(len(runes), 255)])
		}
	}
	return fields.Error()
}

const occurrenceCollection = "ll_recurring_occurrences"

func hasRecurringOccurrence(tx core.App, schedule *core.Record, on string) (bool, error) {
	_, err := tx.FindFirstRecordByFilter(occurrenceCollection,
		"company = {:company} && schedule_kind = {:kind} && schedule_id = {:schedule} && scheduled_on = {:on}",
		dbx.Params{"company": schedule.GetString("company"), "kind": schedule.Collection().Name, "schedule": schedule.Id, "on": on})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func saveRecurringOccurrence(tx core.App, schedule *core.Record, on string) error {
	col, err := tx.FindCollectionByNameOrId(occurrenceCollection)
	if err != nil {
		return err
	}
	rec := core.NewRecord(col)
	rec.Set("company", schedule.GetString("company"))
	rec.Set("schedule_kind", schedule.Collection().Name)
	rec.Set("schedule_id", schedule.Id)
	rec.Set("scheduled_on", on)
	return tx.Save(rec)
}
