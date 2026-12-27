package ledger

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
)

const auditActionBankStatementUndone = "bank_statement_import.undone"

// BankStatementUndoError says in plain words why an import can't be undone.
type BankStatementUndoError struct{ Message string }

func (e *BankStatementUndoError) Error() string { return e.Message }

func (e *BankStatementUndoError) Unwrap() error { return ErrBankStatementImportConflict }

type BankStatementUndoInput struct {
	ImportID        int64 `json:"import_id"`
	ConfirmWarnings bool  `json:"confirm_warnings,omitempty"`
}

type BankStatementUndoResult struct {
	Import BankStatementImportSummary `json:"import"`
	// VoidedCount is how many entries the import had added to the books.
	VoidedCount int `json:"voided_count"`
	// ReturnedToReview counts other statements' lines that pointed at one of
	// those entries, such as the far side of a transfer.
	ReturnedToReview      int  `json:"returned_to_review"`
	ReconciliationRemoved bool `json:"reconciliation_removed"`
}

// UndoBankStatementImport takes a committed statement back out: it voids every
// entry the import added, unticks its lines from open reconciliations, and
// marks the import undone so the same file can be imported again. Entries that
// were already in the books and only matched stay as they are. Each reversal
// carries the entry's own date, so past months read as if the import never
// happened; a locked period, a filed tax return or a finished reconciliation
// refuses the whole undo.
func (s *Service) UndoBankStatementImport(ctx context.Context, actor *access.Principal, companyID string, input BankStatementUndoInput) (BankStatementUndoResult, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return BankStatementUndoResult{}, access.ErrInvalidActor
	}
	var out BankStatementUndoResult
	err := s.runV1Tx(ctx, func(tx core.App) error {
		out = BankStatementUndoResult{}
		tenant, err := s.authorizer.AuthorizeInTx(tx, actor, companyID, bankStatementImportWriteAuthOptions)
		if err != nil {
			return err
		}
		company := tenant.Company
		importRec, err := findBankStatementImportByPublicID(tx, company.Id, input.ImportID)
		if err != nil {
			return err
		}
		switch importRec.GetString("status") {
		case BankStatementImportStatusCommitted:
		case BankStatementImportStatusUndone:
			return &BankStatementUndoError{"This import has already been undone."}
		default:
			return &BankStatementUndoError{"Only a committed import can be undone."}
		}
		if reconciliation := importRec.GetString("bank_reconciliation"); reconciliation != "" {
			locked, err := isBankReconciliationLocked(tx, company.Id, reconciliation)
			if err != nil {
				return err
			}
			if locked {
				return &BankStatementUndoError{"This statement's reconciliation is finished. Undo the reconciliation first, then undo the import."}
			}
		}
		lines, err := tx.FindRecordsByFilter(CollectionBankStatementLines,
			"company = {:company} && bank_statement_import = {:import}", "line_order,public_id", 0, 0,
			dbx.Params{"company": company.Id, "import": importRec.Id})
		if err != nil {
			return fmt.Errorf("load statement lines to undo: %w", err)
		}

		entries, err := entriesAddedByImport(tx, company.Id, lines)
		if err != nil {
			return err
		}
		dates := make([]DateOnly, 0, len(entries))
		for _, entry := range entries {
			dates = append(dates, DateOnly(entry.GetString("entry_date")))
		}
		warnCheck, err := checkPeriodDates(company, dates, input.ConfirmWarnings)
		if err != nil {
			return err
		}

		now := time.Now().UTC()
		// Ticks to take off open reconciliations, by journal line.
		ticks := map[int64]bool{}
		for _, line := range lines {
			if id := lookupRecordPublicID(tx, CollectionJournalLines, line.GetString("matched_journal_line")); id > 0 {
				ticks[id] = true
			}
		}
		// Detach first, so nothing below sees these lines as claimed.
		for _, line := range lines {
			if err := detachStatementLine(tx, line, StatementLineMatchStatusIgnored); err != nil {
				return err
			}
		}
		voided := make([]int64, 0, len(entries))
		for _, entry := range entries {
			entryLines, err := loadJournalLines(tx, company.Id, entry.Id)
			if err != nil {
				return err
			}
			for _, line := range entryLines {
				ticks[line.GetInt64("public_id")] = true
			}
			returned, err := returnLinesOnEntryToReview(tx, company.Id, entry.Id)
			if err != nil {
				return err
			}
			out.ReturnedToReview += returned
			if err := voidImportedEntry(ctx, tx, tenant, entry, now); err != nil {
				return undoEntryError(entry, err)
			}
			voided = append(voided, entry.GetInt64("public_id"))
		}

		if err := untickOpenReconciliations(tx, tenant, ticks, now); err != nil {
			return err
		}
		out.ReconciliationRemoved, err = s.dropEmptyImportReconciliation(tx, actor, tenant, importRec)
		if err != nil {
			return err
		}
		if importRec, err = tx.FindRecordById(CollectionBankStatementImports, importRec.Id); err != nil {
			return err
		}
		matched, created := importRec.GetInt64("matched_count"), importRec.GetInt64("created_count")
		importRec.Set("status", BankStatementImportStatusUndone)
		importRec.Set("bank_reconciliation", "")
		importRec.Set("matched_count", 0)
		importRec.Set("created_count", 0)
		if err := tx.Save(importRec); err != nil {
			return fmt.Errorf("mark bank statement import undone: %w", err)
		}
		out.VoidedCount = len(voided)
		if out.Import, err = buildBankStatementImportSummary(tx, company.Id, importRec); err != nil {
			return err
		}
		payload := map[string]any{
			"public_id":                input.ImportID,
			"account_id":               out.Import.AccountID,
			"voided_journal_entry_ids": voided,
			"voided_count":             len(voided),
			"previous_matched_count":   matched,
			"previous_created_count":   created,
			"returned_to_review_count": out.ReturnedToReview,
			"reconciliation_removed":   out.ReconciliationRemoved,
		}
		attachWarningAudit(payload, warnCheck)
		return writeBankStatementAudit(tx, tenant, now, auditResourceBankStatementImport, auditActionBankStatementUndone, importRec.Id, payload)
	})
	if err != nil {
		return BankStatementUndoResult{}, err
	}
	return out, nil
}

// entriesAddedByImport returns the live entries these lines created, once each.
// It leaves out an entry someone already voided, and an expense made from a
// receipt in the document inbox: that expense stands on its own, and importing
// the statement again will match it.
func entriesAddedByImport(tx core.App, companyID string, lines []*core.Record) ([]*core.Record, error) {
	seen := map[string]bool{}
	var out []*core.Record
	for _, line := range lines {
		id := line.GetString("created_journal_entry")
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		entry, err := tx.FindRecordById(CollectionJournalEntries, id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if entry.GetString("company") != companyID || !entry.GetBool("is_posted") || isVoided(entry) {
			continue
		}
		if entry.GetString("source_kind") == ExpenseSourceKind {
			fromInbox, err := expenseCameFromInbox(tx, companyID, entry.Id)
			if err != nil {
				return nil, err
			}
			if fromInbox {
				continue
			}
		}
		out = append(out, entry)
	}
	return out, nil
}

func expenseCameFromInbox(tx core.App, companyID, entryID string) (bool, error) {
	var count int
	err := tx.DB().NewQuery(`
		SELECT COUNT(*) FROM inbox_items item
		JOIN expenses expense ON expense.company = item.company AND expense.public_id = item.promoted_document_id
		WHERE item.company = {:company} AND item.promoted_document_type = 'expense' AND expense.journal_entry = {:entry}
	`).Bind(dbx.Params{"company": companyID, "entry": entryID}).Row(&count)
	return count > 0, err
}

// voidImportedEntry voids the document behind an entry on the entry's own date.
func voidImportedEntry(ctx context.Context, tx core.App, tenant *access.AuthorizedTenant, entry *core.Record, now time.Time) error {
	date, err := ParseDateOnly(entry.GetString("entry_date"))
	if err != nil {
		return err
	}
	document := func(collection string) (*core.Record, error) {
		return tx.FindFirstRecordByFilter(collection, "company = {:company} && journal_entry = {:entry}",
			dbx.Params{"company": tenant.Company.Id, "entry": entry.Id})
	}
	switch kind := entry.GetString("source_kind"); kind {
	case BankStatementImportSourceKind:
		_, err := voidSubledgerJournalAtInTx(tx, tenant, entry.Id, "Undo statement import: "+entry.GetString("entry_no"), now, date)
		return err
	case ExpenseSourceKind:
		expense, err := document(CollectionExpenses)
		if err != nil {
			return err
		}
		_, err = voidExpenseInTx(tx, tenant, expense, expenseVoidOptions{voidDate: string(date), confirmWarnings: true, nowUTC: now})
		return err
	case BillPaymentSourceKind:
		payment, err := document(CollectionBillPayments)
		if err != nil {
			return err
		}
		return voidBillPaymentInTx(ctx, tx, tenant, payment, now, date)
	case "customer_receipt":
		receipt, err := document(CollectionCustomerReceipts)
		if err != nil {
			return err
		}
		return voidCustomerReceiptInTx(ctx, tx, tenant, receipt, now, date)
	case "deposit":
		deposit, err := document(CollectionDeposits)
		if err != nil {
			return err
		}
		return voidPostedDepositAtInTx(tx, tenant, deposit, date)
	case transferSourceKind:
		transfer, err := document(CollectionTransfers)
		if err != nil {
			return err
		}
		return voidTransferInTx(tx, tenant, transfer, now, date)
	default:
		return fmt.Errorf("%w: unsupported source %q", ErrBankStatementImportConflict, kind)
	}
}

// undoEntryError names the entry that stopped the undo. Period, tax and
// unexpected errors keep their own meaning.
func undoEntryError(entry *core.Record, err error) error {
	name := fmt.Sprintf("Entry %s from %s", entry.GetString("entry_no"), entry.GetString("entry_date"))
	switch {
	case errors.Is(err, ErrJournalConflict):
		return &BankStatementUndoError{name + " has been reconciled. Undo that reconciliation first, then undo the import."}
	case errors.Is(err, ErrInvalidDocument), errors.Is(err, ErrDocumentConflict):
		detail := strings.TrimPrefix(strings.TrimPrefix(err.Error(), ErrInvalidDocument.Error()+": "), ErrDocumentConflict.Error()+": ")
		return &BankStatementUndoError{name + " can't be undone: " + detail}
	default:
		return fmt.Errorf("undo entry %s: %w", entry.GetString("entry_no"), err)
	}
}

func detachStatementLine(tx core.App, line *core.Record, status string) error {
	line.Set("match_status", status)
	line.Set("matched_journal_line", "")
	line.Set("created_journal_entry", "")
	line.Set("has_match_confidence", false)
	line.Set("match_confidence", 0)
	line.Set("match_reason", "")
	if err := tx.Save(line); err != nil {
		return fmt.Errorf("detach statement line: %w", err)
	}
	return nil
}

// returnLinesOnEntryToReview frees other statements' lines that were recorded
// or matched as an entry that is about to be voided.
func returnLinesOnEntryToReview(tx core.App, companyID, entryID string) (int, error) {
	var ids []string
	if err := tx.DB().NewQuery(`
		SELECT id FROM ` + CollectionBankStatementLines + `
		WHERE company = {:company} AND (created_journal_entry = {:entry} OR matched_journal_line IN (
			SELECT id FROM ` + CollectionJournalLines + ` WHERE company = {:company} AND journal_entry = {:entry}
		))
	`).Bind(dbx.Params{"company": companyID, "entry": entryID}).Column(&ids); err != nil {
		return 0, fmt.Errorf("find statement lines on a voided entry: %w", err)
	}
	imports := map[string]bool{}
	for _, id := range ids {
		line, err := tx.FindRecordById(CollectionBankStatementLines, id)
		if err != nil {
			return 0, err
		}
		if err := detachStatementLine(tx, line, StatementLineMatchStatusUnmatched); err != nil {
			return 0, err
		}
		imports[line.GetString("bank_statement_import")] = true
	}
	for id := range imports {
		var matched, created int
		if err := tx.DB().NewQuery(`
			SELECT COALESCE(SUM(match_status = 'matched'), 0), COALESCE(SUM(match_status = 'created'), 0)
			FROM `+CollectionBankStatementLines+` WHERE bank_statement_import = {:import}
		`).Bind(dbx.Params{"import": id}).Row(&matched, &created); err != nil {
			return 0, err
		}
		importRec, err := tx.FindRecordById(CollectionBankStatementImports, id)
		if err != nil {
			return 0, err
		}
		importRec.Set("matched_count", matched)
		importRec.Set("created_count", created)
		if err := tx.Save(importRec); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

func untickOpenReconciliations(tx core.App, tenant *access.AuthorizedTenant, ticks map[int64]bool, now time.Time) error {
	if len(ticks) == 0 {
		return nil
	}
	open, err := tx.FindRecordsByFilter(CollectionBankReconciliations, "company = {:company} && status = {:status}", "", 0, 0,
		dbx.Params{"company": tenant.Company.Id, "status": BankReconciliationStatusInProgress})
	if err != nil {
		return fmt.Errorf("load open reconciliations: %w", err)
	}
	for _, rec := range open {
		before := decodeMarkedLineIDs(rec)
		after := slices.DeleteFunc(slices.Clone(before), func(id int64) bool { return ticks[id] })
		if len(after) == len(before) {
			continue
		}
		rec.Set("marked_line_ids", nonNilInt64Slice(after))
		if err := tx.Save(rec); err != nil {
			return fmt.Errorf("untick undone statement lines: %w", err)
		}
		if err := writeBankReconciliationAudit(tx, tenant, now, auditActionBankReconciliationUpdated, rec.Id, map[string]any{
			"public_id": rec.GetInt64("public_id"), "before_count": len(before), "after_count": len(after),
			"before_ids": before, "after_ids": after,
		}); err != nil {
			return err
		}
	}
	return nil
}

// dropEmptyImportReconciliation cancels the open reconciliation this import
// started, unless anyone has used it for something else since.
func (s *Service) dropEmptyImportReconciliation(tx core.App, actor *access.Principal, tenant *access.AuthorizedTenant, importRec *core.Record) (bool, error) {
	id := importRec.GetString("bank_reconciliation")
	if id == "" {
		return false, nil
	}
	rec, err := tx.FindRecordById(CollectionBankReconciliations, id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if rec.GetString("service_charge_entry") != "" || rec.GetString("interest_earned_entry") != "" ||
		rec.GetInt64("service_charge_cents") != 0 || rec.GetInt64("interest_earned_cents") != 0 {
		return false, nil
	}
	var started, sharing int
	if err := tx.DB().NewQuery(`
		SELECT COUNT(*) FROM ll_audit_rows
		WHERE company = {:company} AND resource_type = {:type} AND resource_id = {:id} AND action = {:action}
		  AND CAST(json_extract(payload, '$.source_import_id') AS INTEGER) = {:import}
	`).Bind(dbx.Params{
		"company": tenant.Company.Id, "type": auditResourceBankReconciliation, "id": rec.Id,
		"action": auditActionBankReconciliationStarted, "import": importRec.GetInt64("public_id"),
	}).Row(&started); err != nil {
		return false, fmt.Errorf("find who started the reconciliation: %w", err)
	}
	if err := tx.DB().NewQuery(`
		SELECT COUNT(*) FROM ` + CollectionBankStatementImports + `
		WHERE company = {:company} AND bank_reconciliation = {:rec} AND id != {:id}
	`).Bind(dbx.Params{"company": tenant.Company.Id, "rec": rec.Id, "id": importRec.Id}).Row(&sharing); err != nil {
		return false, err
	}
	if started == 0 || sharing > 0 {
		return false, nil
	}
	// A new reconciliation starts with lines cleared before the app tracked
	// reconciliations. Those ticks are not anyone's work.
	legacy, err := findLegacyClearedLinePublicIDs(tx, tenant.Company.Id, rec.GetString("account"))
	if err != nil {
		return false, err
	}
	for _, marked := range decodeMarkedLineIDs(rec) {
		if !slices.Contains(legacy, marked) {
			return false, nil
		}
	}
	// The import still points at the reconciliation; let go before deleting it.
	importRec.Set("bank_reconciliation", "")
	if err := tx.Save(importRec); err != nil {
		return false, err
	}
	_, err = s.deleteBankReconciliationInTx(tx, actor, tenant.Company.Id, rec.GetInt64("public_id"), BankReconciliationStatusInProgress)
	return err == nil, err
}
