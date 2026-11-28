package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

const journalLinesTaxCodeIndex = "idx_journal_lines_company_tax_code"

func init() {
	m.Register(func(txApp core.App) error {
		journalLines, err := txApp.FindCollectionByNameOrId("journal_lines")
		if err != nil {
			return fmt.Errorf("find journal_lines collection: %w", err)
		}
		taxCodes, err := txApp.FindCollectionByNameOrId("tax_codes")
		if err != nil {
			return fmt.Errorf("find tax_codes collection: %w", err)
		}

		// Optional non-cascading reporting-tag relation matching Laravel's
		// nullable journal_lines.tax_code_id. Leaving CascadeDelete false and
		// Required false lets PocketBase clear references to '' if a tax code
		// record is deleted without deleting journal lines.
		if journalLines.Fields.GetByName("tax_code") == nil {
			journalLines.Fields.Add(singleRelation("tax_code", taxCodes.Id, false))
		}
		journalLines.AddIndex(journalLinesTaxCodeIndex, false, "`company`, `tax_code`", "`tax_code` != ''")
		if err := txApp.Save(journalLines); err != nil {
			return fmt.Errorf("add journal_lines.tax_code relation: %w", err)
		}
		return nil
	}, func(txApp core.App) error {
		journalLines, err := txApp.FindCollectionByNameOrId("journal_lines")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("find journal_lines collection: %w", err)
		}
		journalLines.RemoveIndex(journalLinesTaxCodeIndex)
		journalLines.Fields.RemoveByName("tax_code")
		if err := txApp.Save(journalLines); err != nil {
			return fmt.Errorf("drop journal_lines.tax_code relation: %w", err)
		}
		return nil
	})
}
