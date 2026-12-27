package ledger

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"github.com/compdani/lineledger/internal/access"
)

// maxReviewMatchCandidates bounds the entries offered for one review line.
const maxReviewMatchCandidates = 10

// ErrBankStatementPossibleMatch is returned when a review line that may already
// be in the books is recorded again before someone settles the match.
var ErrBankStatementPossibleMatch = errors.New("this transaction may already be in the books: confirm the match, or mark it as not a match first")

// refusePossibleStatementMatch stops a review line with an open match
// suggestion from posting a second entry for the same money.
func refusePossibleStatementMatch(line *core.Record) error {
	if line.GetString("match_status") == StatementLineMatchStatusSuggested && line.GetString("matched_journal_line") != "" {
		return ErrBankStatementPossibleMatch
	}
	return nil
}

// ConfirmReviewStatementLineMatch settles a review line against an entry that
// is already in the books. Nothing posts. journalLineID 0 takes the entry the
// matcher suggested; another ID picks a different entry of the same amount.
func (s *Service) ConfirmReviewStatementLineMatch(ctx context.Context, actor *access.Principal, companyID string, lineID, journalLineID int64) (BankStatementLineResult, error) {
	return s.settleReviewMatch(ctx, actor, companyID, lineID, func(tx core.App, tenant *access.AuthorizedTenant, line, importRec *core.Record) (string, error) {
		sc, err := loadImportCommitContextInTx(tx, tenant.Company, importRec.GetInt64("public_id"), BankStatementImportStatusCommitted, "confirm a match")
		if err != nil {
			return "", err
		}
		// The entry may have been ticked or reconciled since the import; it is
		// still the same transaction.
		sc.allowCleared = true
		selection := BankStatementMatchSelection{StatementLineID: lineID}
		if journalLineID > 0 {
			selection.JournalLineID = &journalLineID
		}
		if _, _, err := applyConfirmMatchesInTx(tx, sc, []BankStatementMatchSelection{selection}); err != nil {
			return "", err
		}
		importRec.Set("matched_count", countLinesWithStatus(sc.lines, StatementLineMatchStatusMatched))
		return "bank_statement_line.match_confirmed", tx.Save(importRec)
	})
}

// RejectReviewStatementLineMatch marks the suggested entry as a different
// transaction, so the review line can be recorded, split or excluded.
func (s *Service) RejectReviewStatementLineMatch(ctx context.Context, actor *access.Principal, companyID string, lineID int64) (BankStatementLineResult, error) {
	return s.settleReviewMatch(ctx, actor, companyID, lineID, func(tx core.App, _ *access.AuthorizedTenant, line, _ *core.Record) (string, error) {
		line.Set("match_status", StatementLineMatchStatusUnmatched)
		line.Set("matched_journal_line", "")
		line.Set("has_match_confidence", false)
		line.Set("match_confidence", 0)
		line.Set("match_reason", "")
		return "bank_statement_line.match_rejected", tx.Save(line)
	})
}

func (s *Service) settleReviewMatch(
	ctx context.Context,
	actor *access.Principal,
	companyID string,
	lineID int64,
	settle func(tx core.App, tenant *access.AuthorizedTenant, line, importRec *core.Record) (string, error),
) (BankStatementLineResult, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return BankStatementLineResult{}, access.ErrInvalidActor
	}
	var out BankStatementLineResult
	err := s.runV1Tx(ctx, func(tx core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(tx, actor, companyID, bankStatementImportWriteAuthOptions)
		if err != nil {
			return err
		}
		line, err := findBankStatementLineByPublicID(tx, tenant.Company.Id, lineID)
		if err != nil {
			return err
		}
		if err := requireCommittedStatementLine(tx, tenant.Company.Id, line); err != nil {
			return err
		}
		if line.GetString("match_status") != StatementLineMatchStatusSuggested || line.GetString("created_journal_entry") != "" {
			return fmt.Errorf("%w: this line has no possible match to settle", ErrBankStatementImportConflict)
		}
		suggested := lookupRecordPublicID(tx, CollectionJournalLines, line.GetString("matched_journal_line"))
		importRec, err := tx.FindRecordById(CollectionBankStatementImports, line.GetString("bank_statement_import"))
		if err != nil {
			return err
		}
		action, err := settle(tx, tenant, line, importRec)
		if err != nil {
			return err
		}
		if line, err = tx.FindRecordById(CollectionBankStatementLines, line.Id); err != nil {
			return err
		}
		if err := writeBankStatementAudit(tx, tenant, time.Now().UTC(), auditResourceBankStatementLine, action, line.Id, map[string]any{
			"public_id":                 lineID,
			"bank_statement_import_id":  importRec.GetInt64("public_id"),
			"suggested_journal_line_id": suggested,
			"matched_journal_line_id":   lookupRecordPublicID(tx, CollectionJournalLines, line.GetString("matched_journal_line")),
			"amount_cents":              line.GetInt64("amount_cents"),
		}); err != nil {
			return err
		}
		out, err = buildBankStatementLineResult(tx, tenant.Company.Id, importRec.GetInt64("public_id"),
			lookupRecordPublicID(tx, CollectionAccounts, line.GetString("account")), line)
		return err
	})
	return out, err
}

// reviewMatchCandidates finds the unclaimed entries a review line may already
// be recorded as, nearest date first. pools caches the entries per account.
func reviewMatchCandidates(app core.App, company, account, line *core.Record, hidePayroll bool, pools map[string]map[Cents][]*ledgerCandidate) ([]BankStatementMatchedCandidate, error) {
	currency := effectiveAccountCurrency(company, account)
	pool, ok := pools[account.Id]
	if !ok {
		var err error
		pool, err = loadCandidateBookLines(app, company.Id, account.Id, currency, currency != normalizedCompanyHomeCurrency(company), "", hidePayroll)
		if err != nil {
			return nil, err
		}
		pools[account.Id] = pool
	}
	amount := Cents(line.GetInt64("amount_cents"))
	suggested := line.GetString("matched_journal_line")
	found := slices.Clone(pool[amount])
	if !slices.ContainsFunc(found, func(c *ledgerCandidate) bool { return c.RecordID == suggested }) {
		cleared, err := clearedReviewCandidate(app, company.Id, account.Id, suggested, hidePayroll)
		if err != nil {
			return nil, err
		}
		if cleared != nil {
			found = append(found, cleared)
		}
	}
	date := line.GetString("txn_date")
	slices.SortStableFunc(found, func(a, b *ledgerCandidate) int {
		if (a.RecordID == suggested) != (b.RecordID == suggested) {
			if a.RecordID == suggested {
				return -1
			}
			return 1
		}
		return absInt(daysApart(a.EntryDate, date)) - absInt(daysApart(b.EntryDate, date))
	})
	out := make([]BankStatementMatchedCandidate, 0, min(len(found), maxReviewMatchCandidates))
	for _, c := range found[:min(len(found), maxReviewMatchCandidates)] {
		out = append(out, BankStatementMatchedCandidate{
			JournalLineID: c.PublicID, JournalEntryID: c.JournalEntryID, EntryNo: c.EntryNo, EntryDate: c.EntryDate,
			AmountCents: amount, CurrencyCode: currency, EntryMemo: c.EntryMemo, LineMemo: c.LineMemo,
		})
	}
	return out, nil
}

// clearedReviewCandidate returns the suggested entry when it left the open
// pool because it was ticked or reconciled. It returns nil when the entry was
// voided or now belongs to another statement line.
func clearedReviewCandidate(app core.App, companyID, accountID, lineID string, hidePayroll bool) (*ledgerCandidate, error) {
	if lineID == "" {
		return nil, nil
	}
	line, err := app.FindRecordById(CollectionJournalLines, lineID)
	if err != nil || line.GetString("company") != companyID || !line.GetBool("is_posted") {
		return nil, nil
	}
	entry, err := app.FindRecordById(CollectionJournalEntries, line.GetString("journal_entry"))
	if err != nil || !entry.GetBool("is_posted") || strings.TrimSpace(entry.GetString("voided_at")) != "" {
		return nil, nil
	}
	claimed, err := loadCommittedMatchedJournalLineRecordIDs(app, companyID, accountID, "")
	if err != nil {
		return nil, err
	}
	if _, taken := claimed[lineID]; taken {
		return nil, nil
	}
	entryMemo, lineMemo := entry.GetString("memo"), line.GetString("memo")
	if hidePayroll && IsPayrollSource(entry.GetString("source_kind")) {
		entryMemo, lineMemo = HiddenPayrollMemo, HiddenPayrollMemo
	}
	return &ledgerCandidate{
		RecordID: line.Id, PublicID: line.GetInt64("public_id"),
		JournalEntryID: entry.GetInt64("public_id"), EntryNo: entry.GetString("entry_no"), EntryDate: entry.GetString("entry_date"),
		EntryMemo: entryMemo, LineMemo: lineMemo,
	}, nil
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
