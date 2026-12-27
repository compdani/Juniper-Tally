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
	"github.com/compdani/lineledger/internal/auth"
)

const currencyRevaluations = "currency_revaluations"

type CurrencyRevaluationResult struct {
	ID             int64             `json:"id"`
	AsOf           DateOnly          `json:"as_of_date"`
	RateSnapshot   map[string]string `json:"rate_snapshot"`
	JournalEntryID int64             `json:"journal_entry_id"`
	ReversalID     int64             `json:"reversal_entry_id"`
}

// RevalueCurrency marks monetary balances to the closing rate and posts the
// next-day backout in the same transaction. What is left on an account with no
// foreign balance is cleared for good. A zero adjustment returns nil.
func (s *Service) RevalueCurrency(ctx context.Context, actor *access.Principal, companyID string, asOf DateOnly, overrides map[string]string) (*CurrencyRevaluationResult, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return nil, access.ErrInvalidActor
	}
	date, err := ParseDateOnly(string(asOf))
	if err != nil {
		return nil, err
	}
	reversalDate, err := addDays(date, 1)
	if err != nil {
		return nil, err
	}
	var result *CurrencyRevaluationResult
	err = s.runV1Tx(ctx, func(tx core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(tx, actor, companyID, access.CompanyAuthOptions{
			AllowedAudiences: []access.ActorKind{access.ActorStaff}, AllSections: []auth.Section{auth.SectionSettings},
		})
		if err != nil {
			return err
		}
		company := tenant.Company
		if !company.GetBool("multicurrency_enabled") {
			return nil
		}
		prior, err := tx.FindFirstRecordByFilter(currencyRevaluations, "company = {:company} && as_of_date = {:date}",
			dbx.Params{"company": company.Id, "date": string(date)})
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if prior != nil {
			return fmt.Errorf("%w: a currency revaluation already exists for %s", ErrDocumentConflict, date)
		}
		book, err := loadAccountBook(ctx, tx, company.Id)
		if err != nil {
			return err
		}
		lines, cleared, snapshot, err := revaluationLines(ctx, tx, company, book, date, overrides)
		if err != nil || len(lines)+len(cleared) == 0 {
			return err
		}
		periods := []DateOnly{date}
		if len(lines) > 0 {
			periods = append(periods, reversalDate)
		}
		for _, period := range periods {
			if err := enforceCompanyLockDate(company, period); err != nil {
				return err
			}
		}
		col, err := tx.FindCollectionByNameOrId(currencyRevaluations)
		if err != nil {
			return err
		}
		id, err := NextSequence(tx, currencyRevaluations+".public_id")
		if err != nil {
			return err
		}
		record := core.NewRecord(col)
		record.Set("public_id", id)
		record.Set("company", company.Id)
		record.Set("as_of_date", string(date))
		record.Set("rate_snapshot", snapshot)
		if err := tx.Save(record); err != nil {
			return err
		}
		now := time.Now().UTC()
		memo := "Home currency adjustment " + string(date)
		journal, journalID, _, _, err := postSubledgerJournalWithSourceInTx(tx, tenant,
			date, memo, "currency_revaluation", record.Id, id, true, slices.Concat(lines, cleared), now)
		if err != nil {
			return err
		}
		record.Set("journal_entry", journal.Id)
		var reversalID int64
		if len(lines) > 0 {
			for i := range lines {
				lines[i].debit, lines[i].credit = lines[i].credit, lines[i].debit
			}
			reversal, publicID, _, _, err := postSubledgerJournalWithSourceInTx(tx, tenant,
				reversalDate, "Reversal — "+memo, "currency_revaluation", record.Id, id, true, lines, now)
			if err != nil {
				return err
			}
			reversalID = publicID
			record.Set("reversal_entry", reversal.Id)
		}
		if err := tx.Save(record); err != nil {
			return err
		}
		if err := writeDocumentAuditRow(tx, tenant, now, "currency_revaluation.posted", "currency_revaluation", record.Id,
			map[string]any{"as_of_date": date, "journal_id": journalID, "reversal_id": reversalID, "rate_snapshot": snapshot}); err != nil {
			return err
		}
		result = &CurrencyRevaluationResult{id, date, snapshot, journalID, reversalID}
		return nil
	})
	return result, err
}

// revaluationLines returns the adjustments to back out the next day and the ones
// that stay: residuals on accounts whose foreign balance is gone.
func revaluationLines(ctx context.Context, tx core.App, company *core.Record, book *accountBook, date DateOnly, overrides map[string]string) (lines, cleared []subledgerJournalLine, snapshot map[string]string, err error) {
	homeCurrency := normalizedCompanyHomeCurrency(company)
	var balances []struct {
		ID      string `db:"id"`
		Subtype string `db:"subtype"`
		Code    string `db:"currency_code"`
		Home    int64  `db:"home_cents"`
		Foreign int64  `db:"foreign_cents"`
	}
	err = tx.DB().NewQuery(`
		SELECT a.id, a.subtype, a.currency_code,
		       SUM(j.debit_cents - j.credit_cents) AS home_cents,
		       SUM(j.foreign_debit_cents - j.foreign_credit_cents) AS foreign_cents
		FROM accounts a
		JOIN journal_lines j ON j.account = a.id AND j.company = a.company AND j.is_posted = 1 AND j.entry_date <= {:date}
		WHERE a.company = {:company} AND a.currency_code != '' AND a.currency_code != {:home}
		  AND a.subtype IN ('bank', 'credit_card', 'accounts_receivable', 'accounts_payable')
		GROUP BY a.id, a.subtype, a.currency_code
		HAVING SUM(j.foreign_debit_cents - j.foreign_credit_cents) != 0
		    OR SUM(j.debit_cents - j.credit_cents) != 0
		ORDER BY a.code, a.id
	`).WithContext(ctx).Bind(dbx.Params{"company": company.Id, "date": date, "home": homeCurrency}).All(&balances)
	if err != nil {
		return nil, nil, nil, err
	}
	rates := make(map[string]string, len(overrides))
	for code, raw := range overrides {
		code = strings.ToUpper(strings.TrimSpace(code))
		rate, ok := NormalizeFXRate(raw)
		if !ok || !IsSelectableCurrency(code) || code == homeCurrency || rates[code] != "" {
			return nil, nil, nil, fmt.Errorf("%w: invalid closing rate for %s", ErrInvalidExchangeRate, code)
		}
		rates[code] = rate
	}
	snapshot = make(map[string]string)
	var total, clearedTotal Cents
	unsettled := map[AgingKind]map[string]bool{}
	for _, balance := range balances {
		rate := rates[balance.Code]
		if balance.Foreign == 0 {
			// A drained foreign account is worth nothing at any rate: revalue
			// its residual home balance to zero without needing a rate.
			adjustment, err := Cents(0).Sub(Cents(balance.Home))
			if err != nil {
				return nil, nil, nil, err
			}
			account := book.byID[balance.ID]
			if account == nil {
				return nil, nil, nil, fmt.Errorf("%w: currency revaluation account is unavailable", ErrInvalidDocument)
			}
			// Open documents offset by unapplied credit still carry an exchange
			// difference that settling them will post, so that one is backed out.
			settled := true
			if kind, ok := controlAgingKinds[balance.Subtype]; ok {
				if unsettled[kind] == nil {
					if unsettled[kind], err = unsettledCurrencies(ctx, tx, company, kind, date); err != nil {
						return nil, nil, nil, err
					}
				}
				settled = !unsettled[kind][balance.Code]
			}
			if settled {
				clearedTotal, err = clearedTotal.Add(adjustment)
			} else {
				total, err = total.Add(adjustment)
			}
			if err != nil {
				return nil, nil, nil, err
			}
			if snapshot[balance.Code] == "" {
				// Record the closing rate when one is on file; the adjustment
				// itself does not depend on it.
				if rate == "" {
					if found, lookupErr := LookupExchangeRate(tx, company.Id, balance.Code, homeCurrency, date); lookupErr == nil {
						rate = found
					} else if !errors.Is(lookupErr, ErrMissingExchangeRate) {
						return nil, nil, nil, lookupErr
					}
				}
				if rate == "" {
					rate = "0"
				}
				snapshot[balance.Code] = rate
			}
			line := subledgerJournalLine{
				account: account, debit: int64(max(adjustment, 0)), credit: int64(max(-adjustment, 0)), memo: "Unrealized FX revaluation",
			}
			if settled {
				line.memo = "Exchange difference on a settled balance"
				cleared = append(cleared, line)
			} else {
				lines = append(lines, line)
			}
			continue
		}
		if rate == "" {
			rate, err = LookupExchangeRate(tx, company.Id, balance.Code, homeCurrency, date)
			if err != nil {
				return nil, nil, nil, err
			}
			rates[balance.Code] = rate
		}
		value, err := Cents(balance.Foreign).MultiplyDecimal(rate, RoundHalfAwayFromZero)
		if err != nil {
			return nil, nil, nil, err
		}
		adjustment, err := value.Sub(Cents(balance.Home))
		if err != nil {
			return nil, nil, nil, err
		}
		if adjustment == 0 {
			continue
		}
		account := book.byID[balance.ID]
		if account == nil {
			return nil, nil, nil, fmt.Errorf("%w: currency revaluation account is unavailable", ErrInvalidDocument)
		}
		total, err = total.Add(adjustment)
		if err != nil {
			return nil, nil, nil, err
		}
		snapshot[balance.Code] = rate
		lines = append(lines, subledgerJournalLine{
			account: account, debit: int64(max(adjustment, 0)), credit: int64(max(-adjustment, 0)), memo: "Unrealized FX revaluation",
		})
	}
	if total != 0 {
		gainLoss := book.byID[company.GetString("unrealized_gain_loss_account")]
		if gainLoss == nil || accountDeleted(gainLoss) || !gainLoss.GetBool("is_active") || !isCompanyHomeCurrency(company, gainLoss.GetString("currency_code")) {
			return nil, nil, nil, fmt.Errorf("%w: configure the Unrealized Gain/Loss account", ErrInvalidDocument)
		}
		lines = append(lines, subledgerJournalLine{
			account: gainLoss, debit: int64(max(-total, 0)), credit: int64(max(total, 0)), memo: "Unrealized exchange gain/loss",
		})
	}
	if clearedTotal != 0 {
		account, err := resolveExchangeGainLossAccountInTx(company, book)
		if err != nil {
			return nil, nil, nil, err
		}
		cleared = append(cleared, realizedExchangeLine(account, int64(-clearedTotal)))
	}
	return lines, cleared, snapshot, nil
}

var controlAgingKinds = map[string]AgingKind{
	"accounts_receivable": AgingReceivable,
	"accounts_payable":    AgingPayable,
}

// unsettledCurrencies lists the currencies with documents still open at date.
func unsettledCurrencies(ctx context.Context, tx core.App, company *core.Record, kind AgingKind, date DateOnly) (map[string]bool, error) {
	docs, err := OpenDocumentsAsOf(ctx, tx, company, kind, string(date))
	if err != nil {
		return nil, err
	}
	open := make(map[string]bool)
	for _, doc := range docs {
		open[strings.ToUpper(strings.TrimSpace(doc.Currency))] = true
	}
	return open, nil
}
