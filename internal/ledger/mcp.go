package ledger

import (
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
	if err != nil || isSourceLinked(entry) || isVoided(entry) || entry.GetString("reverses_entry") != "" || entry.GetString("reversed_by_entry") != "" {
		return nil, nil, ErrJournalConflict
	}
	rows, err := loadJournalLines(app, company, entry.Id)
	if err != nil {
		return nil, nil, err
	}
	if err = ensureLinesNotClearedOrReconciled(app, company, rows); err != nil {
		return nil, nil, err
	}
	return entry, rows, nil
}

func MCPTransferAccount(company, account *core.Record) bool {
	return isTransferAccount(account) && effectiveAccountCurrency(company, account) == normalizedCompanyHomeCurrency(company)
}
