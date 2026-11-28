package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// contactRESTTextMax is the Laravel StoreContactRequest / UpdateContactRequest
// max for the name, phone, tax, and address strings the v1 resource accepts.
// The phase-5 contacts collection stored shorter limits for the web directory.
const contactRESTTextMax = 255

// contactPhase5TextMax restores the limits createContactsCollection shipped.
// Country stays at 8: the v1 rule is exactly 2 characters, and QuickBooks
// import already stores a 2-letter code in that column.
var contactPhase5TextMax = map[string]int{
	"first_name":           120,
	"last_name":            120,
	"phone":                64,
	"tax_number":           64,
	"billing_city":         120,
	"billing_region":       120,
	"billing_postal_code":  40,
	"shipping_city":        120,
	"shipping_region":      120,
	"shipping_postal_code": 40,
}

var contactDefaultRelations = []struct {
	field string
	index string
}{
	{"default_terms", "idx_contacts_company_default_terms"},
	{"default_tax_code", "idx_contacts_company_default_tax_code"},
	{"default_income_account", "idx_contacts_company_default_income_account"},
	{"default_expense_account", "idx_contacts_company_default_expense_account"},
}

func init() {
	m.Register(func(txApp core.App) error {
		contacts, err := txApp.FindCollectionByNameOrId("contacts")
		if err != nil {
			return fmt.Errorf("find contacts collection: %w", err)
		}
		terms, err := txApp.FindCollectionByNameOrId("payment_terms")
		if err != nil {
			return fmt.Errorf("find payment_terms collection: %w", err)
		}
		taxCodes, err := txApp.FindCollectionByNameOrId("tax_codes")
		if err != nil {
			return fmt.Errorf("find tax_codes collection: %w", err)
		}
		accounts, err := txApp.FindCollectionByNameOrId("accounts")
		if err != nil {
			return fmt.Errorf("find accounts collection: %w", err)
		}

		// The v1 contact body accepts these strings at the Laravel max. Raising
		// the column max does not change the web directory's own shorter checks.
		for name := range contactPhase5TextMax {
			field, ok := contacts.Fields.GetByName(name).(*core.TextField)
			if !ok {
				return fmt.Errorf("contacts.%s is not a text field", name)
			}
			field.Max = contactRESTTextMax
		}
		if contacts.Fields.GetByName("account_no") == nil {
			contacts.Fields.Add(&core.TextField{Name: "account_no", Max: 100})
		}
		// BoolField's zero is false, which already matches the Laravel column
		// default. The v1 create path leaves the flag false when the body omits it.
		if contacts.Fields.GetByName("invoice_emails_enabled") == nil {
			contacts.Fields.Add(&core.BoolField{Name: "invoice_emails_enabled"})
		}
		if contacts.Fields.GetByName("reminder_emails_enabled") == nil {
			contacts.Fields.Add(&core.BoolField{Name: "reminder_emails_enabled"})
		}

		// Optional non-cascading relations match Laravel's nullable foreign keys
		// with nullOnDelete. Deleting a term, tax code, or account clears the
		// pointer and leaves the contact in place.
		targets := map[string]string{
			"default_terms":           terms.Id,
			"default_tax_code":        taxCodes.Id,
			"default_income_account":  accounts.Id,
			"default_expense_account": accounts.Id,
		}
		for _, rel := range contactDefaultRelations {
			if contacts.Fields.GetByName(rel.field) == nil {
				contacts.Fields.Add(singleRelation(rel.field, targets[rel.field], false))
			}
			if !collectionIndexContains(contacts, rel.index) {
				contacts.AddIndex(rel.index, false, "`company`, `"+rel.field+"`", "`"+rel.field+"` != ''")
			}
		}
		if err := txApp.Save(contacts); err != nil {
			return fmt.Errorf("add contact v1 default fields: %w", err)
		}
		return nil
	}, func(txApp core.App) error {
		contacts, err := txApp.FindCollectionByNameOrId("contacts")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("find contacts collection: %w", err)
		}
		for _, rel := range contactDefaultRelations {
			contacts.RemoveIndex(rel.index)
			contacts.Fields.RemoveByName(rel.field)
		}
		contacts.Fields.RemoveByName("account_no")
		contacts.Fields.RemoveByName("invoice_emails_enabled")
		contacts.Fields.RemoveByName("reminder_emails_enabled")
		for name, max := range contactPhase5TextMax {
			field, ok := contacts.Fields.GetByName(name).(*core.TextField)
			if !ok {
				return fmt.Errorf("contacts.%s is not a text field", name)
			}
			field.Max = max
		}
		if err := txApp.Save(contacts); err != nil {
			return fmt.Errorf("drop contact v1 default fields: %w", err)
		}
		return nil
	})
}
