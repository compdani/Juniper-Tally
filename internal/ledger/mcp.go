package ledger

import (
	"errors"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
)

// MCPDocumentCurrency previews the currency of a new invoice or bill and,
// for a posting, the rate the poster will resolve for the document date.
func MCPDocumentCurrency(app core.App, tenant *access.AuthorizedTenant, contactID int64, date string, post bool) (currency, home, rate string, err error) {
	if tenant == nil || tenant.Company == nil || !tenant.Principal.MatchesCompany(tenant.Company.Id) {
		return "", "", "", access.ErrInvalidActor
	}
	contact, err := findCompanyContactByPublicID(app, tenant.Company.Id, contactID)
	if err != nil {
		return "", "", "", err
	}
	home = normalizedCompanyHomeCurrency(tenant.Company)
	currency = effectiveBillCurrency(tenant.Company, contact)
	if currency == home || !post {
		return currency, home, "", nil
	}
	asOf, err := ParseDateOnly(date)
	if err != nil {
		return "", "", "", err
	}
	rate, err = LookupExchangeRate(app, tenant.Company.Id, currency, home, asOf)
	return currency, home, rate, err
}

// MCPDocumentTotals uses the same line and tax validation as saving a document.
func MCPDocumentTotals(app core.App, tenant *access.AuthorizedTenant, inputs []DocumentLineInput, invoice bool) (Cents, Cents, Cents, error) {
	if tenant == nil || !tenant.Principal.MatchesCompany(tenant.Company.Id) {
		return 0, 0, 0, access.ErrInvalidActor
	}
	company := tenant.Company.Id
	if invoice {
		prepared, _, err := prepareSalesDocumentLines(app, company, inputs, false)
		if err != nil {
			return 0, 0, 0, err
		}
		_, subtotal, tax, total, err := validateDocLinesInTx(app, company, prepared, true)
		return subtotal, tax, total, err
	}
	lines, _, _, _, err := validateDocLinesInTx(app, company, inputs, false)
	if err != nil {
		return 0, 0, 0, err
	}
	return prepareBillTaxes(app, company, inputs, lines)
}

// MCPJournalTotal validates all journal refs and returns the balanced amount.
func MCPJournalTotal(app core.App, tenant *access.AuthorizedTenant, in V1JournalSaveInput) (Cents, error) {
	if tenant == nil || !tenant.Principal.MatchesCompany(tenant.Company.Id) {
		return 0, access.ErrInvalidActor
	}
	_, _, lines, _, err := validateAndResolveV1Save(app, tenant, in)
	if err != nil {
		return 0, err
	}
	if err := ensureV1Balanced(lines); err != nil {
		return 0, err
	}
	var total Cents
	for _, line := range in.Lines {
		total, err = total.Add(line.DebitCents)
		if err != nil {
			return 0, err
		}
	}
	return total, nil
}

func MCPExpensePaymentAccount(account *core.Record) bool {
	return account != nil && account.GetBool("is_active") && isExpensePaymentSourceAccount(account)
}

// CheckMCPWriteLocks checks the accounting lock and any filed returns affected
// by selected tax codes or direct lines on the agencies' liability accounts.
func CheckMCPWriteLocks(app core.App, tenant *access.AuthorizedTenant, date string, accountIDs, taxIDs []int64) error {
	if tenant == nil || !tenant.Principal.MatchesCompany(tenant.Company.Id) {
		return access.ErrInvalidActor
	}
	d, err := ParseDateOnly(date)
	if err != nil {
		return err
	}
	if _, err := checkPeriodDates(tenant.Company, []DateOnly{d}, true); err != nil {
		return err
	}
	company := tenant.Company.Id
	agencyIDs := map[string]bool{}
	for _, id := range taxIDs {
		if id == 0 {
			continue
		}
		rec, err := resolveTaxCodeRecord(app, company, id)
		if err != nil {
			return err
		}
		agencyIDs[rec.GetString("tax_agency")] = true
	}
	for _, id := range accountIDs {
		account, err := findCompanyAccount(app, company, id)
		if err != nil {
			return err
		}
		if account == nil {
			return ErrDocumentNotFound
		}
		if err := addLiabilityAccountAgencies(app, company, account.Id, agencyIDs); err != nil {
			return err
		}
	}
	return ensureTaxAgenciesOpen(app, company, agencyIDs, date)
}

// MCPManualJournal loads a manual journal eligible for a proposed change.
// The mutating service repeats the lock and revision checks on confirmation.
func MCPManualJournal(app core.App, tenant *access.AuthorizedTenant, id int64) (*core.Record, []*core.Record, error) {
	if tenant == nil || !tenant.Principal.MatchesCompany(tenant.Company.Id) {
		return nil, nil, access.ErrInvalidActor
	}
	company := tenant.Company.Id
	entry, err := findJournalEntryByPublicID(app, company, id)
	if err == nil && isSourceLinked(entry) {
		return nil, nil, &V1SourceLinkedError{SourceKind: entry.GetString("source_kind")}
	}
	if err != nil || isVoided(entry) || entry.GetString("reverses_entry") != "" || entry.GetString("reversed_by_entry") != "" {
		return nil, nil, ErrJournalConflict
	}
	rows, err := loadJournalLines(app, company, entry.Id)
	if err != nil {
		return nil, nil, err
	}
	if err = mcpJournalLock(app, company, rows, true); err != nil {
		return nil, nil, err
	}
	return entry, rows, nil
}

func MCPTransferAccount(company, account *core.Record) bool {
	return isTransferAccount(account) && effectiveAccountCurrency(company, account) == normalizedCompanyHomeCurrency(company)
}

// MCPCheckJournal verifies both native record links and imported public-ID links.
// Only a standalone check can be changed through the banking tools.
func MCPCheckJournal(app core.App, tenant *access.AuthorizedTenant, check *core.Record) (*core.Record, error) {
	if tenant == nil || tenant.Company == nil || !tenant.Principal.MatchesCompany(tenant.Company.Id) || check.GetString("company") != tenant.Company.Id {
		return nil, access.ErrInvalidActor
	}
	if err := ensureV1ChequeCanChange(check); err != nil {
		return nil, err
	}
	if check.GetBool("is_opening_balance") {
		return nil, ErrDocumentConflict
	}
	id := check.GetString("journal_entry")
	if check.GetString("status") == "draft" && id == "" {
		return nil, nil
	}
	if check.GetString("status") != "posted" || id == "" {
		return nil, ErrDocumentConflict
	}
	entry, err := app.FindRecordById(CollectionJournalEntries, id)
	if err != nil || entry.GetString("company") != tenant.Company.Id || entry.GetString("source_kind") != "cheque" || !entry.GetBool("is_posted") || isVoided(entry) || entry.GetString("reversed_by_entry") != "" || entry.GetString("reverses_entry") != "" {
		return nil, ErrDocumentConflict
	}
	if entry.GetBool("has_source_public_id") {
		if entry.GetInt64("source_public_id") != check.GetInt64("public_id") {
			return nil, ErrDocumentConflict
		}
	}
	rows, err := loadJournalLines(app, tenant.Company.Id, id)
	if err != nil || len(rows) == 0 {
		return nil, ErrDocumentConflict
	}
	if err := mcpJournalLock(app, tenant.Company.Id, rows, true); err != nil {
		return nil, err
	}
	return entry, nil
}

var ErrMCPCleared = errors.New("journal contains a cleared line")
var ErrMCPReconciled = errors.New("journal belongs to a completed reconciliation")

func mcpJournalLock(app core.App, company string, rows []*core.Record, blockCleared bool) error {
	if err := ensureLinesNotReconciled(app, company, rows); err != nil {
		if errors.Is(err, ErrJournalConflict) {
			return ErrMCPReconciled
		}
		return err
	}
	if blockCleared {
		for _, row := range rows {
			if row.GetString("cleared_at") != "" {
				return ErrMCPCleared
			}
		}
	}
	return nil
}

// MCPBankMemoJournal checks the source link without rebuilding the posting.
func MCPBankMemoJournal(app core.App, t *access.AuthorizedTenant, d *core.Record, kind string) (*core.Record, []*core.Record, error) {
	if t == nil || t.Company == nil || !t.Principal.MatchesCompany(t.Company.Id) || d.GetString("company") != t.Company.Id {
		return nil, nil, access.ErrInvalidActor
	}
	if kind != "deposit" && kind != "cheque" && kind != "transfer" || d.Collection().Name != kind+"s" {
		return nil, nil, ErrDocumentConflict
	}
	if kind == "cheque" {
		if err := ensureV1ChequeCanChange(d); err != nil {
			return nil, nil, err
		}
	}
	if d.GetString("status") != "posted" || d.GetBool("is_opening_balance") || d.GetString("deleted_at") != "" {
		return nil, nil, ErrDocumentConflict
	}
	j, err := app.FindRecordById(CollectionJournalEntries, d.GetString("journal_entry"))
	if err != nil || j.GetString("company") != t.Company.Id || j.GetString("source_kind") != kind || !j.GetBool("is_posted") || isVoided(j) || j.GetString("reversed_by_entry") != "" || j.GetString("reverses_entry") != "" || j.GetString("entry_date") != d.GetString(kind+"_date") {
		return nil, nil, ErrDocumentConflict
	}
	if j.GetBool("has_source_public_id") && j.GetInt64("source_public_id") != d.GetInt64("public_id") {
		return nil, nil, ErrDocumentConflict
	}
	rows, err := loadJournalLines(app, t.Company.Id, j.Id)
	if err != nil {
		return nil, nil, err
	}
	if err := mcpJournalLock(app, t.Company.Id, rows, kind != "deposit"); err != nil {
		return nil, nil, err
	}
	return j, rows, nil
}

// MCPTransferMemo uses the same statement-line label as transfer posting.
func MCPTransferMemo(number, text string) string {
	return composeBankLineMemo("Transfer "+number, text)
}
