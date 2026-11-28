package ledger

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func resolveManualJournalContacts(tx core.App, company string, inputs []LineInput, lines []validatedLine, accounts map[int64]*core.Record) error {
	for i, input := range inputs {
		account := accounts[input.AccountID]
		var contactID string
		if input.ContactID != 0 {
			contact, err := findCompanyContactByPublicID(tx, company, input.ContactID)
			if err != nil {
				return fmt.Errorf("%w: line %d has an invalid contact", ErrInvalidCommand, i+1)
			}
			contactID = contact.Id
		}
		if err := validateManualJournalContact(tx, company, account, contactID); err != nil {
			return err
		}
		lines[i].contactRecordID = contactID
		if err := resolveManualJournalDimensions(tx, company, i, input, &lines[i]); err != nil {
			return err
		}
	}
	return nil
}

// resolveManualJournalDimensions resolves the optional reporting dimensions on
// one manual journal line. Laravel's journal form and SaveJournalEntry accept
// class_id, location_id and fund_id on every line.
func resolveManualJournalDimensions(tx core.App, company string, index int, input LineInput, line *validatedLine) error {
	for _, dimension := range []struct {
		name       string
		input      int64
		collection string
		recID      *string
	}{
		{"class_id", input.ClassID, CollectionClassifications, &line.classRecordID},
		{"location_id", input.LocationID, CollectionLocations, &line.locationRecordID},
		{"fund_id", input.FundID, CollectionFunds, &line.fundRecordID},
	} {
		if dimension.input == 0 {
			continue
		}
		if dimension.input < 0 || dimension.input > MaxSafeCents {
			return fmt.Errorf("%w: line %d has an invalid %s", ErrInvalidCommand, index+1, dimension.name)
		}
		rec, err := findCompanyRecordByPublicID(tx, dimension.collection, company, dimension.input)
		if err != nil {
			return fmt.Errorf("%w: line %d has an invalid %s", ErrInvalidCommand, index+1, dimension.name)
		}
		*dimension.recID = rec.Id
	}
	return nil
}

func validateManualJournalContact(tx core.App, company string, account *core.Record, contactID string) error {
	var role string
	switch account.GetString("subtype") {
	case "accounts_receivable":
		role = "is_customer"
	case "accounts_payable":
		role = "is_vendor"
	}
	if contactID == "" {
		if role == "" {
			return nil
		}
		return fmt.Errorf("%w: a control account line requires a contact", ErrInvalidCommand)
	}
	contact, err := tx.FindRecordById(CollectionContacts, contactID)
	if err != nil || contact.GetString("company") != company || isRecordSoftDeleted(contact) ||
		(role != "" && !contact.GetBool(role)) {
		return fmt.Errorf("%w: the journal line contact cannot be used on this account", ErrInvalidCommand)
	}
	return nil
}
