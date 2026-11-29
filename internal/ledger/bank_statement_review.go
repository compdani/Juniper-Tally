package ledger

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
)

// BankStatementReviewLine is one committed statement line waiting in the For
// Review queue, with the account and import it came from.
type BankStatementReviewLine struct {
	BankStatementLineResult
	ImportStatus string `json:"import_status"`
	AccountName  string `json:"account_name"`
	AccountCode  string `json:"account_code"`
	CurrencyCode string `json:"currency_code,omitempty"`
}

// BankStatementTransferPair is two review lines that look like the two legs of
// one inter-account transfer.
type BankStatementTransferPair struct {
	OutID          int64  `json:"out_id"`
	InID           int64  `json:"in_id"`
	OutAccountID   int64  `json:"out_account_id"`
	InAccountID    int64  `json:"in_account_id"`
	OutAccountName string `json:"out_account_name"`
	InAccountName  string `json:"in_account_name"`
	AmountCents    Cents  `json:"amount_cents"`
	TxnDate        string `json:"txn_date"`
	DaysApart      int    `json:"days_apart"`
}

var bankStatementReviewAuth = access.CompanyAuthOptions{
	AllowedAudiences: []access.ActorKind{access.ActorStaff, access.ActorAPIKey},
	AllSections:      []auth.Section{auth.SectionBanking},
	RequiredScopes:   []string{"banking:write"},
}

// ListReviewBankStatementLines returns every committed-import line still
// waiting for review (unmatched or suggested), or the excluded ones when
// showExcluded is true. Staged imports never surface here: their lines post on
// commit, matching Laravel BankStatementLine::scopeForReview.
func (s *Service) ListReviewBankStatementLines(ctx context.Context, actor *access.Principal, companyID string, accountPublicID int64, showExcluded bool) ([]BankStatementReviewLine, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return nil, access.ErrInvalidActor
	}
	tenant, err := s.authorizer.AuthorizeCompanyByID(s.app, actor, companyID, bankStatementImportReadAuthOptions)
	if err != nil {
		return nil, err
	}
	filter := "company = {:company}"
	params := dbx.Params{"company": tenant.Company.Id}
	if showExcluded {
		filter += " && match_status = 'ignored' && created_journal_entry = ''"
	} else {
		filter += " && (match_status = 'unmatched' || match_status = 'suggested') && created_journal_entry = ''"
	}
	if accountPublicID > 0 {
		account, err := findCompanyAccount(s.app, tenant.Company.Id, accountPublicID)
		if err != nil || account == nil {
			return nil, ErrDocumentNotFound
		}
		filter += " && account = {:account}"
		params["account"] = account.Id
	}
	records, err := s.app.FindRecordsByFilter(CollectionBankStatementLines, filter, "txn_date,public_id", 1000, 0, params)
	if err != nil {
		return nil, err
	}
	out := make([]BankStatementReviewLine, 0, len(records))
	for _, record := range records {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		importRec, err := s.app.FindRecordById(CollectionBankStatementImports, record.GetString("bank_statement_import"))
		if err != nil || importRec.GetString("company") != tenant.Company.Id {
			continue
		}
		if strings.TrimSpace(importRec.GetString("status")) != BankStatementImportStatusCommitted {
			continue
		}
		accountRec, err := s.app.FindRecordById(CollectionAccounts, record.GetString("account"))
		if err != nil {
			continue
		}
		projected, err := buildBankStatementLineResult(
			s.app,
			tenant.Company.Id,
			lookupRecordPublicID(s.app, CollectionBankStatementImports, importRec.Id),
			lookupRecordPublicID(s.app, CollectionAccounts, accountRec.Id),
			record,
		)
		if err != nil {
			return nil, err
		}
		out = append(out, BankStatementReviewLine{
			BankStatementLineResult: projected,
			ImportStatus:            importRec.GetString("status"),
			AccountName:             accountRec.GetString("name"),
			AccountCode:             accountRec.GetString("code"),
			CurrencyCode:            accountRec.GetString("currency_code"),
		})
	}
	return out, nil
}

// SetBankStatementLineExcluded ignores (excludes) or restores one review line.
// Ignored lines never post and are not matched by rules or suggestions.
func (s *Service) SetBankStatementLineExcluded(ctx context.Context, actor *access.Principal, companyID string, linePublicID int64, excluded bool) (BankStatementLineResult, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return BankStatementLineResult{}, access.ErrInvalidActor
	}
	var out BankStatementLineResult
	err := s.app.RunInTransaction(func(txApp core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(txApp, actor, companyID, bankStatementReviewAuth)
		if err != nil {
			return err
		}
		record, err := findBankStatementLineByPublicID(txApp, tenant.Company.Id, linePublicID)
		if err != nil {
			return err
		}
		if record.GetString("created_journal_entry") != "" || record.GetString("matched_journal_line") != "" {
			return fmt.Errorf("%w: the statement line is already on the books", ErrBankStatementImportConflict)
		}
		if err := requireCommittedStatementLine(txApp, tenant.Company.Id, record); err != nil {
			return err
		}
		if excluded {
			record.Set("match_status", StatementLineMatchStatusIgnored)
		} else {
			if record.GetString("match_status") != StatementLineMatchStatusIgnored {
				return fmt.Errorf("%w: only an excluded line can be restored", ErrBankStatementImportConflict)
			}
			record.Set("match_status", StatementLineMatchStatusUnmatched)
			record.Set("match_reason", "")
			record.Set("has_match_confidence", false)
			record.Set("match_confidence", 0)
		}
		if err := txApp.Save(record); err != nil {
			return err
		}
		out, err = buildBankStatementLineResult(txApp, tenant.Company.Id,
			lookupRecordPublicID(txApp, CollectionBankStatementImports, record.GetString("bank_statement_import")),
			lookupRecordPublicID(txApp, CollectionAccounts, record.GetString("account")), record)
		return err
	})
	if err != nil {
		return BankStatementLineResult{}, err
	}
	return out, nil
}

// SuggestBankStatementTransfers finds an outflow and matching inflow of equal
// magnitude on different bank/credit-card accounts in the review queue.
func (s *Service) SuggestBankStatementTransfers(ctx context.Context, actor *access.Principal, companyID string) ([]BankStatementTransferPair, error) {
	lines, err := s.ListReviewBankStatementLines(ctx, actor, companyID, 0, false)
	if err != nil {
		return nil, err
	}
	filtered := make([]BankStatementReviewLine, 0, len(lines))
	for _, line := range lines {
		rec, err := s.app.FindRecordById(CollectionAccounts, recordIDByPublicID(s.app, CollectionAccounts, line.AccountID))
		if err != nil {
			continue
		}
		switch rec.GetString("subtype") {
		case "bank", "credit_card":
			filtered = append(filtered, line)
		}
	}
	outs := make([]BankStatementReviewLine, 0)
	ins := make([]BankStatementReviewLine, 0)
	for _, line := range filtered {
		if line.AmountCents < 0 {
			outs = append(outs, line)
		} else if line.AmountCents > 0 {
			ins = append(ins, line)
		}
	}
	sort.SliceStable(outs, func(i, j int) bool {
		if outs[i].TxnDate != outs[j].TxnDate {
			return outs[i].TxnDate < outs[j].TxnDate
		}
		return outs[i].ID < outs[j].ID
	})
	used := map[int64]bool{}
	pairs := make([]BankStatementTransferPair, 0)
	for _, out := range outs {
		best := -1
		bestDays := 1 << 30
		for index, in := range ins {
			if used[in.ID] || in.AccountID == out.AccountID {
				continue
			}
			if in.AmountCents != -out.AmountCents {
				continue
			}
			if currencyKey(in.CurrencyCode) != currencyKey(out.CurrencyCode) {
				continue
			}
			days := daysApart(in.TxnDate, out.TxnDate)
			if days < 0 {
				days = -days
			}
			if days <= 3 && days < bestDays {
				best, bestDays = index, days
			}
		}
		if best < 0 {
			continue
		}
		in := ins[best]
		used[in.ID] = true
		pairs = append(pairs, BankStatementTransferPair{
			OutID: out.ID, InID: in.ID,
			OutAccountID: out.AccountID, InAccountID: in.AccountID,
			OutAccountName: accountDisplay(out), InAccountName: accountDisplay(in),
			AmountCents: -out.AmountCents, TxnDate: out.TxnDate, DaysApart: bestDays,
		})
	}
	return pairs, nil
}

func accountDisplay(line BankStatementReviewLine) string {
	code := strings.TrimSpace(line.AccountCode)
	name := strings.TrimSpace(line.AccountName)
	if code == "" {
		return name
	}
	return code + " — " + name
}

func currencyKey(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if value == "" {
		return "USD"
	}
	return value
}

func daysApart(left, right string) int {
	l, err := time.Parse(time.DateOnly, left)
	if err != nil {
		return 1 << 30
	}
	r, err := time.Parse(time.DateOnly, right)
	if err != nil {
		return 1 << 30
	}
	return int(l.Sub(r).Hours() / 24)
}

// RecordBankStatementTransferPair posts the inter-account transfer the review
// pair represents and stamps both statement lines as created against it.
func (s *Service) RecordBankStatementTransferPair(ctx context.Context, actor *access.Principal, companyID string, outPublicID, inPublicID int64) (TransferResult, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return TransferResult{}, access.ErrInvalidActor
	}
	var result TransferResult
	err := s.app.RunInTransaction(func(txApp core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(txApp, actor, companyID, bankStatementReviewAuth)
		if err != nil {
			return err
		}
		outLine, err := findBankStatementLineByPublicID(txApp, tenant.Company.Id, outPublicID)
		if err != nil {
			return err
		}
		inLine, err := findBankStatementLineByPublicID(txApp, tenant.Company.Id, inPublicID)
		if err != nil {
			return err
		}
		for _, line := range []*core.Record{outLine, inLine} {
			if err := requireCommittedStatementLine(txApp, tenant.Company.Id, line); err != nil {
				return err
			}
			if line.GetString("created_journal_entry") != "" || line.GetString("matched_journal_line") != "" {
				return fmt.Errorf("%w: a selected statement line is already on the books", ErrBankStatementImportConflict)
			}
			status := line.GetString("match_status")
			if status != StatementLineMatchStatusUnmatched && status != StatementLineMatchStatusSuggested {
				return fmt.Errorf("%w: a selected statement line is not in review", ErrBankStatementImportConflict)
			}
		}
		outAmount := outLine.GetInt64("amount_cents")
		inAmount := inLine.GetInt64("amount_cents")
		if outAmount >= 0 || inAmount <= 0 || outAmount != -inAmount {
			return fmt.Errorf("%w: transfer legs must be equal and opposite", ErrInvalidDocument)
		}
		outAccount, err := txApp.FindRecordById(CollectionAccounts, outLine.GetString("account"))
		if err != nil {
			return err
		}
		inAccount, err := txApp.FindRecordById(CollectionAccounts, inLine.GetString("account"))
		if err != nil {
			return err
		}
		if outAccount.Id == inAccount.Id {
			return fmt.Errorf("%w: transfer legs must use different accounts", ErrInvalidDocument)
		}
		if currencyKey(outAccount.GetString("currency_code")) != currencyKey(inAccount.GetString("currency_code")) {
			return fmt.Errorf("%w: cross-currency statement transfers need the transfer form", ErrInvalidDocument)
		}
		rec, err := saveTransferInTx(txApp, tenant, TransferInput{
			FromAccountID:   outAccount.GetInt64("public_id"),
			ToAccountID:     inAccount.GetInt64("public_id"),
			TransferDate:    outLine.GetString("txn_date"),
			FromAmountCents: Cents(-outAmount),
			ToAmountCents:   Cents(inAmount),
			Memo:            strings.TrimSpace(outLine.GetString("description")),
		})
		if err != nil {
			return err
		}
		if _, err := postTransferInTx(ctx, txApp, tenant, rec); err != nil {
			return err
		}
		result, err = loadTransferResultInTx(txApp, rec)
		if err != nil {
			return err
		}
		entry, err := txApp.FindRecordById(CollectionJournalEntries, rec.GetString("journal_entry"))
		if err != nil {
			return err
		}
		entryPubID := entry.GetInt64("public_id")
		outJournalLine, err := txApp.FindFirstRecordByFilter(CollectionJournalLines,
			"company = {:company} && journal_entry = {:entry} && account = {:account}",
			dbx.Params{"company": tenant.Company.Id, "entry": entry.Id, "account": outAccount.Id})
		if err != nil {
			return err
		}
		inJournalLine, err := txApp.FindFirstRecordByFilter(CollectionJournalLines,
			"company = {:company} && journal_entry = {:entry} && account = {:account}",
			dbx.Params{"company": tenant.Company.Id, "entry": entry.Id, "account": inAccount.Id})
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		for _, pair := range []struct {
			line *core.Record
			jl   *core.Record
			acc  *core.Record
		}{
			{outLine, outJournalLine, outAccount},
			{inLine, inJournalLine, inAccount},
		} {
			pair.line.Set("created_journal_entry", entry.Id)
			pair.line.Set("matched_journal_line", pair.jl.Id)
			pair.line.Set("match_status", StatementLineMatchStatusCreated)
			if pair.line.GetString("suggested_account") == "" {
				pair.line.Set("suggested_account", pair.acc.Id)
			}
			if err := txApp.Save(pair.line); err != nil {
				return err
			}
		}
		if err := writeBankStatementAudit(txApp, tenant, now, auditResourceBankStatementLine, "bank_statement_line.transfer_paired", outLine.Id,
			map[string]any{"in_line_id": inLine.GetInt64("public_id"), "entry_id": entryPubID, "transfer_id": result.ID}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return TransferResult{}, err
	}
	return result, nil
}

func requireCommittedStatementLine(app core.App, companyID string, line *core.Record) error {
	importRec, err := app.FindRecordById(CollectionBankStatementImports, line.GetString("bank_statement_import"))
	if err != nil || importRec.GetString("company") != companyID {
		return ErrBankStatementLineNotFound
	}
	if strings.TrimSpace(importRec.GetString("status")) != BankStatementImportStatusCommitted {
		return fmt.Errorf("%w: the statement import must be committed first", ErrBankStatementImportConflict)
	}
	return nil
}

func recordIDByPublicID(app core.App, collection string, publicID int64) string {
	record, err := app.FindFirstRecordByFilter(collection, "public_id = {:id}", dbx.Params{"id": publicID})
	if err != nil {
		return ""
	}
	return record.Id
}
