package migrations

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

const accountsDefaultTaxCodeIndex = "idx_accounts_company_default_tax_code"

func init() {
	m.Register(func(txApp core.App) error {
		accounts, err := txApp.FindCollectionByNameOrId("accounts")
		if err != nil {
			return fmt.Errorf("find accounts collection: %w", err)
		}
		taxCodes, err := txApp.FindCollectionByNameOrId("tax_codes")
		if err != nil {
			return fmt.Errorf("find tax_codes collection: %w", err)
		}

		// Optional non-cascading relation matching Laravel's nullable
		// accounts.default_tax_code_id foreign key with nullOnDelete.
		// CascadeDelete false and Required false let PocketBase clear the
		// reference when the tax code is deleted without deleting the account.
		if accounts.Fields.GetByName("default_tax_code") == nil {
			accounts.Fields.Add(singleRelation("default_tax_code", taxCodes.Id, false))
		}
		if !collectionIndexContains(accounts, accountsDefaultTaxCodeIndex) {
			accounts.AddIndex(accountsDefaultTaxCodeIndex, false, "`company`, `default_tax_code`", "`default_tax_code` != ''")
		}
		if err := txApp.Save(accounts); err != nil {
			return fmt.Errorf("add accounts.default_tax_code relation: %w", err)
		}
		return nil
	}, func(txApp core.App) error {
		accounts, err := txApp.FindCollectionByNameOrId("accounts")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("find accounts collection: %w", err)
		}
		accounts.RemoveIndex(accountsDefaultTaxCodeIndex)
		accounts.Fields.RemoveByName("default_tax_code")
		if err := txApp.Save(accounts); err != nil {
			return fmt.Errorf("drop accounts.default_tax_code relation: %w", err)
		}
		return nil
	})
}

func collectionIndexContains(col *core.Collection, name string) bool {
	for _, idx := range col.Indexes {
		if strings.Contains(idx, name) {
			return true
		}
	}
	return false
}
