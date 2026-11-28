package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

const (
	bankImportProfileMappingJSONMax = 256 << 10 // 256 KiB
	bankStatementImportMetaJSONMax  = 2 << 20   // 2 MiB: holds probe samples + bounded diagnostics
	bankStatementLineRawJSONMax     = 256 << 10 // 256 KiB
)

var (
	bankStatementFormats = []string{
		"csv",
		"xlsx",
		"ofx",
		"qfx",
		"qbo",
		"pdf",
	}

	bankStatementImportStatuses = []string{
		"uploaded",
		"parsing",
		"needs_mapping",
		"parsed",
		"matching",
		"ready",
		"committed",
		"failed",
	}

	bankStatementLineMatchStatuses = []string{
		"unmatched",
		"suggested",
		"matched",
		"created",
		"ignored",
		"duplicate",
	}

	bankStatementSuggestionSources = []string{
		"rule",
		"history",
		"open_bill",
		"contact_default",
		"ai",
		"user",
	}
)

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
		contacts, err := txApp.FindCollectionByNameOrId("contacts")
		if err != nil {
			return fmt.Errorf("find contacts collection: %w", err)
		}
		bills, err := txApp.FindCollectionByNameOrId("bills")
		if err != nil {
			return fmt.Errorf("find bills collection: %w", err)
		}
		taxCodes, err := txApp.FindCollectionByNameOrId("tax_codes")
		if err != nil {
			return fmt.Errorf("find tax_codes collection: %w", err)
		}
		bankReconciliations, err := txApp.FindCollectionByNameOrId("bank_reconciliations")
		if err != nil {
			return fmt.Errorf("find bank_reconciliations collection: %w", err)
		}

		profiles, err := createBankImportProfilesCollection(txApp, companies, accounts, users)
		if err != nil {
			return err
		}

		imports, err := createBankStatementImportsCollection(txApp, companies, accounts, bankReconciliations, profiles, users)
		if err != nil {
			return err
		}

		if err := createBankStatementLinesCollection(
			txApp,
			companies,
			imports,
			accounts,
			journalLines,
			journalEntries,
			contacts,
			bills,
			taxCodes,
		); err != nil {
			return err
		}

		return nil
	}, func(txApp core.App) error {
		for _, name := range []string{
			"bank_statement_lines",
			"bank_statement_imports",
			"bank_import_profiles",
		} {
			col, err := txApp.FindCollectionByNameOrId(name)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return fmt.Errorf("find %s collection: %w", name, err)
			}
			if err := txApp.Delete(col); err != nil {
				return fmt.Errorf("delete %s collection: %w", name, err)
			}
		}
		return nil
	})
}

func createBankImportProfilesCollection(
	txApp core.App,
	companies, accounts, users *core.Collection,
) (*core.Collection, error) {
	// Locked collection: every List/View/Create/Update/Delete rule stays nil.
	// All reads and mutations execute through internal/ledger inside tenant-
	// authorized Banking checks.
	company := singleRelation("company", companies.Id, true)
	company.CascadeDelete = true

	col := core.NewBaseCollection("bank_import_profiles")
	col.Fields.Add(
		publicIDField(),
		company,
		singleRelation("account", accounts.Id, false),
		&core.TextField{Name: "name", Required: true, Max: 255},
		&core.SelectField{Name: "source_format", Values: bankStatementFormats, Required: true, MaxSelect: 1},
		&core.JSONField{Name: "mapping", Required: true, MaxSize: bankImportProfileMappingJSONMax},
		&core.TextField{Name: "header_signature", Max: 64},
		&core.NumberField{
			Name:    "usage_count",
			OnlyInt: true,
			Min:     numberLimit(0),
			Max:     numberLimit(maxSafeNumber),
		},
		&core.DateField{Name: "last_used_at"},
		singleRelation("created_by_user", users.Id, false),
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)

	col.AddIndex("idx_bank_import_profiles_public_id", true, "`public_id`", "")
	col.AddIndex("idx_bank_import_profiles_company_public_id", false, "`company`, `public_id`", "")
	col.AddIndex("idx_bank_import_profiles_company_account", false, "`company`, `account`", "")
	col.AddIndex("idx_bank_import_profiles_company_header_signature", false, "`company`, `header_signature`", "")

	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("create bank_import_profiles collection: %w", err)
	}
	return col, nil
}

func createBankStatementImportsCollection(
	txApp core.App,
	companies, accounts, bankReconciliations, profiles, users *core.Collection,
) (*core.Collection, error) {
	// Locked collection: every List/View/Create/Update/Delete rule stays nil.
	// Raw uploaded file storage (attachments) is deferred to the attachments
	// storage slice; this table stores bounded source hashes/sizes and parsed
	// preview metadata without creating unprotected files.
	company := singleRelation("company", companies.Id, true)
	company.CascadeDelete = true

	col := core.NewBaseCollection("bank_statement_imports")
	col.Fields.Add(
		publicIDField(),
		company,
		singleRelation("account", accounts.Id, true),
		singleRelation("bank_reconciliation", bankReconciliations.Id, false),
		singleRelation("bank_import_profile", profiles.Id, false),
		&core.SelectField{Name: "source_format", Values: bankStatementFormats, Required: true, MaxSelect: 1},
		&core.TextField{Name: "original_filename", Max: 255},
		&core.TextField{Name: "source_sha256", Max: 64},
		&core.NumberField{
			Name:    "size_bytes",
			OnlyInt: true,
			Min:     numberLimit(0),
			Max:     numberLimit(maxSafeNumber),
		},
		&core.SelectField{Name: "status", Values: bankStatementImportStatuses, Required: true, MaxSelect: 1},
		&core.TextField{Name: "statement_begin_date", Max: 10, Pattern: isoDatePattern},
		&core.TextField{Name: "statement_end_date", Max: 10, Pattern: isoDatePattern},
		&core.BoolField{Name: "has_statement_begin_balance"},
		centsField("statement_begin_balance_cents", true),
		&core.BoolField{Name: "has_statement_end_balance"},
		centsField("statement_end_balance_cents", true),
		&core.JSONField{Name: "mapping", MaxSize: bankImportProfileMappingJSONMax},
		&core.JSONField{Name: "parse_meta", MaxSize: bankStatementImportMetaJSONMax},
		&core.NumberField{
			Name:    "line_count",
			OnlyInt: true,
			Min:     numberLimit(0),
			Max:     numberLimit(maxSafeNumber),
		},
		&core.NumberField{
			Name:    "matched_count",
			OnlyInt: true,
			Min:     numberLimit(0),
			Max:     numberLimit(maxSafeNumber),
		},
		&core.NumberField{
			Name:    "created_count",
			OnlyInt: true,
			Min:     numberLimit(0),
			Max:     numberLimit(maxSafeNumber),
		},
		&core.NumberField{
			Name:    "duplicate_count",
			OnlyInt: true,
			Min:     numberLimit(0),
			Max:     numberLimit(maxSafeNumber),
		},
		&core.TextField{Name: "error_message", Max: longTextMax},
		singleRelation("created_by_user", users.Id, false),
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)

	col.AddIndex("idx_bank_statement_imports_public_id", true, "`public_id`", "")
	col.AddIndex("idx_bank_statement_imports_company_public_id", false, "`company`, `public_id`", "")
	col.AddIndex("idx_bank_statement_imports_company_account_status", false, "`company`, `account`, `status`", "")
	col.AddIndex("idx_bank_statement_imports_company_profile", false, "`company`, `bank_import_profile`", "`bank_import_profile` != ''")
	col.AddIndex("idx_bank_statement_imports_company_reconciliation", false, "`company`, `bank_reconciliation`", "`bank_reconciliation` != ''")

	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("create bank_statement_imports collection: %w", err)
	}
	return col, nil
}

func createBankStatementLinesCollection(
	txApp core.App,
	companies, imports, accounts, journalLines, journalEntries, contacts, bills, taxCodes *core.Collection,
) error {
	// Locked collection: every List/View/Create/Update/Delete rule stays nil.
	// Lines cascade when their parent company or bank_statement_import is deleted,
	// matching Laravel's cascadeOnDelete foreign keys. Optional ledger/suggestion
	// links stay non-cascading (nullOnDelete equivalent).
	company := singleRelation("company", companies.Id, true)
	company.CascadeDelete = true

	stmtImport := singleRelation("bank_statement_import", imports.Id, true)
	stmtImport.CascadeDelete = true

	col := core.NewBaseCollection("bank_statement_lines")
	col.Fields.Add(
		publicIDField(),
		company,
		stmtImport,
		singleRelation("account", accounts.Id, true),
		&core.NumberField{
			Name:    "line_order",
			OnlyInt: true,
			Min:     numberLimit(0),
			Max:     numberLimit(maxSafeNumber),
		},
		&core.TextField{Name: "txn_date", Required: true, Max: 10, Pattern: isoDatePattern},
		centsField("amount_cents", true),
		&core.TextField{Name: "description", Max: longTextMax},
		&core.TextField{Name: "check_number", Max: 255},
		&core.TextField{Name: "reference", Max: 255},
		&core.TextField{Name: "external_id", Max: 255},
		&core.TextField{Name: "fingerprint", Required: true, Max: 64},
		&core.BoolField{Name: "has_balance"},
		centsField("balance_cents", true),
		&core.JSONField{Name: "raw", MaxSize: bankStatementLineRawJSONMax},
		&core.SelectField{Name: "match_status", Values: bankStatementLineMatchStatuses, Required: true, MaxSelect: 1},
		&core.BoolField{Name: "has_match_confidence"},
		&core.NumberField{
			Name:    "match_confidence",
			OnlyInt: true,
			Min:     numberLimit(0),
			Max:     numberLimit(100),
		},
		&core.TextField{Name: "match_reason", Max: 255},
		singleRelation("matched_journal_line", journalLines.Id, false),
		singleRelation("created_journal_entry", journalEntries.Id, false),
		singleRelation("suggested_account", accounts.Id, false),
		singleRelation("suggested_contact", contacts.Id, false),
		singleRelation("suggested_bill", bills.Id, false),
		&core.JSONField{Name: "suggested_bill_allocations", MaxSize: bankStatementLineRawJSONMax},
		singleRelation("suggested_tax_code", taxCodes.Id, false),
		singleRelation("suggested_secondary_tax_code", taxCodes.Id, false),
		&core.SelectField{Name: "suggestion_source", Values: bankStatementSuggestionSources, MaxSelect: 1},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)

	col.AddIndex("idx_bank_statement_lines_public_id", true, "`public_id`", "")
	col.AddIndex("idx_bank_statement_lines_company_public_id", false, "`company`, `public_id`", "")
	col.AddIndex("idx_bank_statement_lines_import_fingerprint", false, "`bank_statement_import`, `fingerprint`", "")
	col.AddIndex("idx_bank_statement_lines_import_order", false, "`company`, `bank_statement_import`, `line_order`, `public_id`", "")
	col.AddIndex("idx_bank_statement_lines_company_account_fingerprint", false, "`company`, `account`, `fingerprint`", "")
	col.AddIndex("idx_bank_statement_lines_company_account_external_id", false, "`company`, `account`, `external_id`", "`external_id` != ''")
	col.AddIndex("idx_bank_statement_lines_company_account_date_amount", false, "`company`, `account`, `txn_date`, `amount_cents`", "")
	col.AddIndex("idx_bank_statement_lines_company_suggested_contact", false, "`company`, `suggested_contact`", "`suggested_contact` != ''")

	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create bank_statement_lines collection: %w", err)
	}
	return nil
}
