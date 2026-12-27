package ledger

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
)

// BankStatementInvoiceAllocation applies part of a deposit to one invoice.
type BankStatementInvoiceAllocation struct {
	InvoiceID   int64 `json:"invoice_id"`
	AmountCents Cents `json:"amount_cents"`
}

// BankStatementOpenInvoiceResult is an invoice a deposit can be applied to.
type BankStatementOpenInvoiceResult struct {
	ID               int64  `json:"id"`
	InvoiceNo        string `json:"invoice_no"`
	DueDate          string `json:"due_date"`
	OpenBalanceCents Cents  `json:"open_balance_cents"`
}

// ListBankStatementLineOpenInvoices returns the customer's open invoices that
// recording this deposit could settle, oldest due date first. Invoices in a
// different currency from the bank account are left out, and a contact who
// isn't a customer has none.
func (s *Service) ListBankStatementLineOpenInvoices(ctx context.Context, actor *access.Principal, companyID string, linePublicID, contactPublicID int64) ([]BankStatementOpenInvoiceResult, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return nil, access.ErrInvalidActor
	}
	if err := ctxErr(ctx); err != nil {
		return nil, err
	}
	if linePublicID <= 0 || linePublicID > MaxSafeCents {
		return nil, ErrBankStatementLineNotFound
	}
	if contactPublicID <= 0 || contactPublicID > MaxSafeCents {
		return nil, fmt.Errorf("%w: choose the customer before listing open invoices", ErrInvalidBankStatementImport)
	}
	line, err := s.loadStatementLineForSettlement(actor, companyID, linePublicID, contactPublicID)
	if err != nil {
		return nil, err
	}
	if line.amountCents < 0 {
		return nil, errInvoiceNeedsDeposit
	}
	out := make([]BankStatementOpenInvoiceResult, 0)
	if !line.contact.GetBool("is_customer") || line.bankSubtype != "bank" {
		return out, nil
	}
	invoices, err := s.app.FindRecordsByFilter(CollectionInvoices,
		"company = {:company} && contact = {:contact} && (status = 'posted' || status = 'partial') && deleted_at = ''",
		"due_date,public_id", 0, 0, dbx.Params{"company": line.company.Id, "contact": line.contact.Id})
	if err != nil {
		return nil, fmt.Errorf("list open invoices for statement line %d: %w", line.publicID, err)
	}
	for _, invoice := range invoices {
		open := documentOpenCents(invoice)
		if open <= 0 || effectiveBillCurrency(line.company, invoice) != line.currency {
			continue
		}
		out = append(out, BankStatementOpenInvoiceResult{
			ID: invoice.GetInt64("public_id"), InvoiceNo: strings.TrimSpace(invoice.GetString("invoice_no")),
			DueDate: strings.TrimSpace(invoice.GetString("due_date")), OpenBalanceCents: Cents(open),
		})
	}
	return out, nil
}

var errInvoiceNeedsDeposit = fmt.Errorf("%w: an invoice can only be paid by money coming in", ErrInvalidBankStatementImport)

func validateInvoiceAllocationShape(input BankStatementLineRecordInput) error {
	if len(input.InvoiceAllocations) == 0 {
		return nil
	}
	if input.BillID != nil || len(input.BillAllocations) > 0 {
		return fmt.Errorf("%w: choose bills or invoices, not both", ErrInvalidBankStatementImport)
	}
	if input.TaxCodeID != nil || input.SecondaryTaxCodeID != nil {
		return fmt.Errorf("%w: an invoice already carries its tax", ErrInvalidBankStatementImport)
	}
	if len(input.InvoiceAllocations) > v1BankingMaxLines {
		return fmt.Errorf("%w: invoice_allocations exceeds maximum size of %d", ErrInvalidBankStatementImport, v1BankingMaxLines)
	}
	seen := make(map[int64]bool, len(input.InvoiceAllocations))
	for i, alloc := range input.InvoiceAllocations {
		if alloc.InvoiceID <= 0 || alloc.InvoiceID > MaxSafeCents {
			return fmt.Errorf("%w: invoice_allocations[%d].invoice_id is invalid", ErrInvalidBankStatementImport, i)
		}
		if alloc.AmountCents <= 0 || int64(alloc.AmountCents) > MaxSafeCents {
			return fmt.Errorf("%w: invoice_allocations[%d].amount_cents must be positive", ErrInvalidBankStatementImport, i)
		}
		if seen[alloc.InvoiceID] {
			return fmt.Errorf("%w: invoice %d appears twice", ErrInvalidBankStatementImport, alloc.InvoiceID)
		}
		seen[alloc.InvoiceID] = true
	}
	return nil
}

// statementReceiptWork is a statement line that has passed the checks every
// recording makes.
type statementReceiptWork struct {
	line, importRec, bank, contact             *core.Record
	linePublicID, importPublicID, bankPublicID int64
	previousStatus                             string
	amountCents                                Cents
	date                                       DateOnly
	homeCurrency, currency                     string
}

// recordBankStatementLineReceiptInTx records a deposit as a customer payment
// that went straight to this bank account, and applies it to the chosen
// invoices. It is the mirror of the bill-payment branch: same currency, live
// balances, and the applied amounts must add up to the deposit.
func recordBankStatementLineReceiptInTx(ctx context.Context, txApp core.App, tenant *access.AuthorizedTenant, work statementReceiptWork, input BankStatementLineRecordInput, nowUTC time.Time) (BankStatementLineRecordResult, error) {
	var none BankStatementLineRecordResult
	company := tenant.Company
	switch {
	case work.contact == nil:
		return none, fmt.Errorf("%w: choose the customer before applying this deposit to their invoices", ErrInvalidBankStatementImport)
	case work.amountCents < 0:
		return none, errInvoiceNeedsDeposit
	case !work.contact.GetBool("is_customer"):
		return none, fmt.Errorf("%w: %s is not a customer — check the contact's roles", ErrInvalidBankStatementImport, work.contact.GetString("display_name"))
	case work.bank.GetString("subtype") != "bank":
		return none, fmt.Errorf("%w: a customer payment can only be deposited to a bank account", ErrInvalidBankStatementImport)
	}

	applications := make([]ReceiptApplicationInput, 0, len(input.InvoiceAllocations))
	var total Cents
	for _, alloc := range input.InvoiceAllocations {
		invoice, err := findCompanyRecordByPublicID(txApp, CollectionInvoices, company.Id, alloc.InvoiceID)
		if err != nil || isRecordSoftDeleted(invoice) {
			return none, fmt.Errorf("%w: invoice %d no longer exists", ErrInvalidBankStatementImport, alloc.InvoiceID)
		}
		no := invoice.GetString("invoice_no")
		if invoice.GetString("contact") != work.contact.Id {
			return none, fmt.Errorf("%w: invoice %s belongs to a different customer", ErrInvalidBankStatementImport, no)
		}
		if currency := effectiveBillCurrency(company, invoice); currency != work.currency {
			return none, fmt.Errorf("%w: invoice %s (%s) and the bank account (%s) use different currencies — record the payment from the Payments screen", ErrInvalidBankStatementImport, no, currency, work.currency)
		}
		if status := invoice.GetString("status"); status != "posted" && status != "partial" {
			return none, fmt.Errorf("%w: invoice %s is no longer open", ErrBankStatementImportConflict, no)
		}
		if open := documentOpenCents(invoice); int64(alloc.AmountCents) > open {
			return none, fmt.Errorf("%w: invoice %s has %s left to pay, less than the amount applied", ErrBankStatementImportConflict, no, formatStatementCents(open))
		}
		if total, err = total.Add(alloc.AmountCents); err != nil {
			return none, err
		}
		applications = append(applications, ReceiptApplicationInput{InvoiceID: alloc.InvoiceID, AmountCents: alloc.AmountCents})
	}
	if total != work.amountCents {
		return none, fmt.Errorf("%w: the amounts applied must add up to the deposit", ErrInvalidBankStatementImport)
	}
	warnCheck, err := checkPeriodDates(company, []DateOnly{work.date}, input.ConfirmWarnings)
	if err != nil {
		return none, err
	}

	memo := strings.TrimSpace(work.line.GetString("description"))
	if memo == "" {
		memo = defaultBankStatementRecordMemo
	}
	reference := strings.TrimSpace(work.line.GetString("reference"))
	if reference == "" {
		reference = strings.TrimSpace(work.line.GetString("check_number"))
	}
	contactID := work.contact.GetInt64("public_id")
	receipt, err := saveCustomerReceiptInTx(ctx, txApp, tenant, tenant.Principal, CustomerReceiptInput{
		ContactID: contactID, ReceiptDate: string(work.date), DepositToAccountID: work.bankPublicID,
		Reference: truncateRunes(reference, bankStatementRecordReferenceMaxRunes), AmountCents: work.amountCents,
		CurrencyCode: work.currency, Memo: memo, Applications: applications,
	}, work.date)
	if err != nil {
		return none, mapBillPaymentRecordError(err)
	}
	if err := postCustomerReceiptInTx(ctx, txApp, tenant, receipt, nowUTC); err != nil {
		return none, mapBillPaymentRecordError(err)
	}
	entry, err := txApp.FindRecordById(CollectionJournalEntries, receipt.GetString("journal_entry"))
	if err != nil {
		return none, err
	}
	entryLines, err := loadJournalLines(txApp, company.Id, entry.Id)
	if err != nil {
		return none, err
	}
	var bankLine, contraLine *core.Record
	for _, line := range entryLines {
		if line.GetString("account") == work.bank.Id {
			bankLine = line
		} else if contraLine == nil && line.GetInt64("credit_cents") > 0 {
			contraLine = line
		}
	}
	if bankLine == nil || contraLine == nil {
		return none, errors.New("customer payment posted without a bank or receivable line")
	}

	line := work.line
	line.Set("suggested_contact", work.contact.Id)
	for _, field := range []string{"suggested_bill", "suggested_tax_code", "suggested_secondary_tax_code"} {
		line.Set(field, "")
	}
	line.Set("suggested_bill_allocations", nil)
	if line.GetString("suggestion_source") == "" {
		line.Set("suggestion_source", StatementSuggestionSourceUser)
	}
	line.Set("created_journal_entry", entry.Id)
	line.Set("matched_journal_line", bankLine.Id)
	line.Set("match_status", StatementLineMatchStatusCreated)
	line.Set("has_match_confidence", false)
	line.Set("match_confidence", 0)
	line.Set("match_reason", "")
	if err := txApp.Save(line); err != nil {
		return none, fmt.Errorf("update recorded bank statement line %d: %w", work.linePublicID, err)
	}
	created, err := countCreatedLinesOnImportInTx(txApp, company.Id, work.importRec.Id)
	if err != nil {
		return none, err
	}
	work.importRec.Set("created_count", created)
	if err := txApp.Save(work.importRec); err != nil {
		return none, fmt.Errorf("update bank statement import %d created_count: %w", work.importPublicID, err)
	}

	receiptID := receipt.GetInt64("public_id")
	home := bankLine.GetInt64("debit_cents")
	payload := map[string]any{
		"branch":                 BankStatementRecordBranchReceipt,
		"public_id":              work.linePublicID,
		"source_import_id":       work.importPublicID,
		"bank_account_id":        work.bankPublicID,
		"contact_id":             contactID,
		"customer_receipt_id":    receiptID,
		"receipt_no":             receipt.GetString("receipt_no"),
		"previous_match_status":  work.previousStatus,
		"journal_entry_id":       entry.GetInt64("public_id"),
		"journal_entry_no":       entry.GetString("entry_no"),
		"bank_journal_line_id":   bankLine.GetInt64("public_id"),
		"contra_journal_line_id": contraLine.GetInt64("public_id"),
		"entry_date":             string(work.date),
		"amount_cents":           int64(work.amountCents),
		"home_amount_cents":      home,
		"account_currency":       work.currency,
		"home_currency":          work.homeCurrency,
	}
	attachWarningAudit(payload, warnCheck)
	if err := writeBankStatementAudit(txApp, tenant, nowUTC, auditResourceBankStatementLine, auditActionBankStatementLineRecorded, line.Id, payload); err != nil {
		return none, err
	}
	lineResult, err := buildBankStatementLineResult(txApp, company.Id, work.importPublicID, work.bankPublicID, line)
	if err != nil {
		return none, err
	}
	return BankStatementLineRecordResult{
		Line: lineResult, ImportID: work.importPublicID,
		JournalEntryID: entry.GetInt64("public_id"), JournalEntryNo: entry.GetString("entry_no"),
		BankJournalLineID: bankLine.GetInt64("public_id"), ContraJournalLineID: contraLine.GetInt64("public_id"),
		CustomerReceiptID: &receiptID, CustomerReceiptNo: receipt.GetString("receipt_no"),
		EntryDate: string(work.date), AccountCurrency: work.currency, HomeCurrency: work.homeCurrency,
		AmountCents: work.amountCents, HomeAmountCents: Cents(home), FXRate: receipt.GetString("fx_rate"),
	}, nil
}

func formatStatementCents(cents int64) string {
	return fmt.Sprintf("%d.%02d", cents/100, cents%100)
}
