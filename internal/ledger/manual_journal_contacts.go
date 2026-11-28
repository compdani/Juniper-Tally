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
