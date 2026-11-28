package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

const (
	bankReconciliationMarkedJSONMax = 2 << 20 // 2 MiB: holds up to 100,000 integer line IDs

	journalLinesAccountBankReconciliationIndex = "idx_journal_lines_company_account_bank_reconciliation"
	journalLinesBankReconciliationIndex        = "idx_journal_lines_company_bank_reconciliation"
)

var bankReconciliationStatuses = []string{"in_progress", "completed"}

func init() {
	m.Register(func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return fmt.Errorf("find companies collection: %w", err)
		}
		users, err := txApp.FindCollectionByNameOrId("users")
		if err != nil {
			return fmt.Errorf("find users collection: %w", err)
		}
		accounts, err := txApp.FindCollectionByNameOrId("accounts")
		if err != nil {
			return fmt.Errorf("find accounts collection: %w", err)
		}
		journalEntries, err := txApp.FindCollectionByNameOrId("journal_entries")
		if err != nil {
			return fmt.Errorf("find journal_entries collection: %w", err)
		}
		journalLines, err := txApp.FindCollectionByNameOrId("journal_lines")
		if err != nil {
			return fmt.Errorf("find journal_lines collection: %w", err)
		}

		// Locked collection: every List/View/Create/Update/Delete rule stays nil.
		// All mutations run through internal/ledger and internal/apiv1 inside
		// tenant-authorized transactions.
		company := singleRelation("company", companies.Id, true)
		company.CascadeDelete = true

		col := core.NewBaseCollection("bank_reconciliations")
		col.Fields.Add(
			publicIDField(),
			company,
			singleRelation("account", accounts.Id, true),
			&core.TextField{Name: "statement_date", Required: true, Max: 10, Pattern: isoDatePattern},
			centsField("beginning_balance_cents", true),
			centsField("ending_balance_cents", true),
			centsField("service_charge_cents", false),
			&core.TextField{Name: "service_charge_date", Max: 10, Pattern: isoDatePattern},
			singleRelation("service_charge_account", accounts.Id, false),
			singleRelation("service_charge_entry", journalEntries.Id, false),
			centsField("interest_earned_cents", false),
			&core.TextField{Name: "interest_earned_date", Max: 10, Pattern: isoDatePattern},
			singleRelation("interest_earned_account", accounts.Id, false),
			singleRelation("interest_earned_entry", journalEntries.Id, false),
			&core.SelectField{Name: "status", Values: bankReconciliationStatuses, Required: true, MaxSelect: 1},
			&core.JSONField{Name: "marked_line_ids", MaxSize: bankReconciliationMarkedJSONMax},
			&core.DateField{Name: "completed_at"},
			singleRelation("completed_by_user", users.Id, false),
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)

		col.AddIndex("idx_bank_reconciliations_public_id", true, "`public_id`", "")
		col.AddIndex("idx_bank_reconciliations_company_public_id", false, "`company`, `public_id`", "")
		col.AddIndex("idx_bank_reconciliations_company_account_status", false, "`company`, `account`, `status`", "")
		col.AddIndex("idx_bank_reconciliations_company_account_in_progress", true, "`company`, `account`", "`status` = 'in_progress'")
		col.AddIndex("idx_bank_reconciliations_company_account_statement_date", false, "`company`, `account`, `statement_date`", "")
		col.AddIndex("idx_bank_reconciliations_company_statement_date", false, "`company`, `statement_date`", "")

		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("create bank_reconciliations collection: %w", err)
		}

		// Optional non-cascading relation mirroring Laravel's nullable
		// journal_lines.bank_reconciliation_id with nullOnDelete. Leaving
		// Required=false and CascadeDelete=false ensures deleting a
		// reconciliation never cascades to journal lines and clears any
		// residual pointer natively.
		if journalLines.Fields.GetByName("bank_reconciliation") == nil {
			journalLines.Fields.Add(singleRelation("bank_reconciliation", col.Id, false))
		}
		journalLines.AddIndex(journalLinesAccountBankReconciliationIndex, false, "`company`, `account`, `bank_reconciliation`", "")
		journalLines.AddIndex(journalLinesBankReconciliationIndex, false, "`company`, `bank_reconciliation`", "`bank_reconciliation` != ''")
		if err := txApp.Save(journalLines); err != nil {
			return fmt.Errorf("add journal_lines.bank_reconciliation relation: %w", err)
		}
		return nil
	}, func(txApp core.App) error {
		journalLines, err := txApp.FindCollectionByNameOrId("journal_lines")
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("find journal_lines collection: %w", err)
		}
		if journalLines != nil {
			journalLines.RemoveIndex(journalLinesAccountBankReconciliationIndex)
			journalLines.RemoveIndex(journalLinesBankReconciliationIndex)
			journalLines.Fields.RemoveByName("bank_reconciliation")
			if err := txApp.Save(journalLines); err != nil {
				return fmt.Errorf("drop journal_lines.bank_reconciliation relation: %w", err)
			}
		}

		col, err := txApp.FindCollectionByNameOrId("bank_reconciliations")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("find bank_reconciliations collection: %w", err)
		}
		if err := txApp.Delete(col); err != nil {
			return fmt.Errorf("delete bank_reconciliations collection: %w", err)
		}
		return nil
	})
}
