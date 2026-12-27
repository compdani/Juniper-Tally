package ledger

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// journalTaxRef is what a journal line can carry that lands on a tax return.
type journalTaxRef struct {
	account, agency, taxCode string
}

func storedJournalTaxRefs(lines []*core.Record) []journalTaxRef {
	refs := make([]journalTaxRef, 0, len(lines))
	for _, line := range lines {
		refs = append(refs, journalTaxRef{line.GetString("account"), line.GetString("tax_agency"), line.GetString("tax_code")})
	}
	return refs
}

func newJournalTaxRefs(lines []validatedLine, accounts map[int64]*core.Record) []journalTaxRef {
	refs := make([]journalTaxRef, 0, len(lines))
	for _, line := range lines {
		ref := journalTaxRef{taxCode: line.taxCodeRecordID}
		if account := accounts[line.accountPublicID]; account != nil {
			ref.account = account.Id
		}
		refs = append(refs, ref)
	}
	return refs
}

func v1JournalTaxRefs(lines []v1ResolvedLine, accounts map[int64]*core.Record) []journalTaxRef {
	refs := make([]journalTaxRef, 0, len(lines))
	for _, line := range lines {
		ref := journalTaxRef{taxCode: line.taxCodeRecordID}
		if account := accounts[line.accountPublicID]; account != nil {
			ref.account = account.Id
		}
		refs = append(refs, ref)
	}
	return refs
}

// ensureJournalTaxOpen refuses a posting on date that would change a filed
// return. A return counts every posted line on the agency's payable account,
// so an ordinary journal can change it without naming a tax code.
func ensureJournalTaxOpen(tx core.App, companyID string, refs []journalTaxRef, date DateOnly) error {
	agencies := map[string]bool{}
	codes := make([]string, 0, len(refs))
	accounts := map[string]bool{}
	for _, ref := range refs {
		codes = append(codes, ref.taxCode)
		if ref.agency != "" {
			agencies[ref.agency] = true
			continue
		}
		if ref.account == "" || accounts[ref.account] {
			continue
		}
		accounts[ref.account] = true
		if err := addLiabilityAccountAgencies(tx, companyID, ref.account, agencies); err != nil {
			return err
		}
	}
	if err := ensureTaxCodeRecordsOpen(tx, companyID, codes, string(date)); err != nil {
		return err
	}
	return ensureTaxAgenciesOpen(tx, companyID, agencies, string(date))
}

func addLiabilityAccountAgencies(tx core.App, companyID, accountID string, into map[string]bool) error {
	agencies, err := tx.FindRecordsByFilter(CollectionTaxAgencies, "company = {:company} && liability_account = {:account}",
		"", 0, 0, dbx.Params{"company": companyID, "account": accountID})
	if err != nil {
		return err
	}
	for _, agency := range agencies {
		into[agency.Id] = true
	}
	return nil
}

func ensureTaxAgenciesOpen(tx core.App, companyID string, agencies map[string]bool, date string) error {
	for agency := range agencies {
		covered, err := filedReturnCoversDate(tx, companyID, agency, date)
		if err != nil {
			return err
		}
		if covered {
			return fmt.Errorf("%w: %s", ErrTaxPeriodFiled, date)
		}
	}
	return nil
}
