package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

const (
	// isoDatePattern is canonical calendar-date text (YYYY-MM-DD). Empty text
	// stays allowed; command code rejects dates that are not real calendar days.
	isoDatePattern = `^[0-9]{4}-[0-9]{2}-[0-9]{2}$`
	// decimalRatePattern matches decimal(18,8) text: up to 10 digits before the
	// point and up to 8 after. Empty text means the rate is absent.
	decimalRatePattern = `^-?(?:0|[1-9][0-9]{0,9})(?:\.[0-9]{1,8})?$`

	longTextMax    = 65535
	jsonPayloadMax = 1 << 20
)

// maxSafeNumber is 2^53-1, the largest integer PocketBase NumberField and the
// web client both store exactly. Signed cent fields use the negation as well.
const maxSafeNumber float64 = 9007199254740991

func numberLimit(v float64) *float64 {
	return &v
}

// Account, cash-flow, and posting-source enums mirror the Laravel enums and the
// journal source_type values that actually post. Manual journals leave
// source_kind empty. Stable snake_case values replace PHP class names.
var (
	accountTypes = []string{"asset", "liability", "equity", "income", "expense"}

	accountSubtypes = []string{
		"bank",
		"accounts_receivable",
		"undeposited_funds",
		"inventory",
		"current_asset",
		"fixed_asset",
		"other_asset",
		"accounts_payable",
		"credit_card",
		"tax_payable",
		"current_liability",
		"long_term_liability",
		"other_liability",
		"equity",
		"retained_earnings",
		"unrestricted_net_assets",
		"restricted_net_assets",
		"endowment_net_assets",
		"income",
		"other_income",
		"cost_of_goods_sold",
		"expense",
		"other_expense",
	}

	normalBalances = []string{"debit", "credit"}

	cashFlowActivities = []string{"operating", "investing", "financing"}

	postingSourceKinds = []string{
		"bank_reconciliation",
		"bank_statement_import",
		"bill",
		"bill_payment",
		"cheque",
		"credit_memo",
		"currency_revaluation",
		"customer_receipt",
		"deposit",
		"donation",
		"expense",
		"grant",
		"invoice",
		"opening_balance",
		"pay_run",
		"payroll_cheque",
		"payroll_remittance",
		"qbd_import",
		"sales_receipt",
		"stock_adjustment",
		"tax_return",
		"tax_return_payment",
		"transfer",
		"vendor_credit",
	}

	// outboxStates starts at pending. Later values are ready for a worker
	// lifecycle and are optional: an empty state is still valid.
	outboxStates = []string{"pending", "leased", "delivered", "failed", "cancelled"}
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

		if err := extendCompaniesForPosting(txApp, companies); err != nil {
			return err
		}

		accounts, err := createAccountsCollection(txApp, companies)
		if err != nil {
			return err
		}
		journals, err := createJournalEntriesCollection(txApp, companies, users)
		if err != nil {
			return err
		}
		if err := createJournalLinesCollection(txApp, companies, journals, accounts); err != nil {
			return err
		}
		if err := createSequencesCollection(txApp); err != nil {
			return err
		}
		if err := createCommandResultsCollection(txApp, companies); err != nil {
			return err
		}
		if err := createOutboxCollection(txApp, companies); err != nil {
			return err
		}
		return nil
	}, func(txApp core.App) error {
		for _, name := range []string{
			"journal_lines",
			"journal_entries",
			"accounts",
			"ll_outbox",
			"ll_command_results",
			"ll_sequences",
		} {
			if col, err := txApp.FindCollectionByNameOrId(name); err == nil && col != nil {
				if err := txApp.Delete(col); err != nil {
					return fmt.Errorf("delete %s collection: %w", name, err)
				}
			}
		}

		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return fmt.Errorf("find companies collection: %w", err)
		}
		companies.Fields.RemoveByName("lock_date")
		companies.Fields.RemoveByName("warn_date")
		if err := txApp.Save(companies); err != nil {
			return fmt.Errorf("drop companies posting dates: %w", err)
		}
		return nil
	})
}

func extendCompaniesForPosting(txApp core.App, companies *core.Collection) error {
	companies.Fields.Add(
		&core.TextField{
			Name:    "lock_date",
			Max:     10,
			Pattern: isoDatePattern,
		},
		&core.TextField{
			Name:    "warn_date",
			Max:     10,
			Pattern: isoDatePattern,
		},
	)
	if err := txApp.Save(companies); err != nil {
		return fmt.Errorf("add companies lock_date and warn_date: %w", err)
	}
	return nil
}

func singleRelation(name, collectionID string, required bool) *core.RelationField {
	return &core.RelationField{
		Name:          name,
		CollectionId:  collectionID,
		Required:      required,
		MaxSelect:     1,
		CascadeDelete: false,
	}
}

func centsField(name string, signed bool) *core.NumberField {
	minValue := float64(0)
	if signed {
		minValue = -maxSafeNumber
	}
	return &core.NumberField{
		Name:    name,
		OnlyInt: true,
		Min:     numberLimit(minValue),
		Max:     numberLimit(maxSafeNumber),
	}
}

func publicIDField() *core.NumberField {
	return &core.NumberField{
		Name:     "public_id",
		Required: true,
		OnlyInt:  true,
		Min:      numberLimit(1),
		Max:      numberLimit(maxSafeNumber),
	}
}

func createAccountsCollection(txApp core.App, companies *core.Collection) (*core.Collection, error) {
	col := core.NewBaseCollection("accounts")
	// API rules stay nil. is_active's Laravel default is true, but BoolField's
	// zero is false, so posting commands must set it on create.
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		&core.TextField{Name: "code", Required: true, Max: 20},
		&core.TextField{Name: "name", Required: true, Max: 255},
		&core.SelectField{Name: "type", Values: accountTypes, Required: true, MaxSelect: 1},
		&core.SelectField{Name: "subtype", Values: accountSubtypes, Required: true, MaxSelect: 1},
		&core.SelectField{Name: "normal_balance", Values: normalBalances, Required: true, MaxSelect: 1},
		&core.BoolField{Name: "is_system"},
		&core.BoolField{Name: "is_active"},
		&core.TextField{Name: "description", Max: longTextMax},
		centsField("balance_cents", true),
		&core.DateField{Name: "deleted_at"},
		&core.TextField{Name: "currency_code", Max: 3},
		&core.SelectField{Name: "cash_flow_activity", Values: cashFlowActivities, MaxSelect: 1},
		&core.TextField{Name: "gifi_code", Max: 4},
		&core.BoolField{Name: "use_in_transfers"},
		&core.BoolField{Name: "use_for_expenses"},
		&core.TextField{Name: "statutory_line", Max: 40},
		&core.TextField{Name: "statutory_label", Max: 120},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_accounts_public_id", true, "`public_id`", "")
	col.AddIndex("idx_accounts_company_code", true, "`company`, `code`", "")
	col.AddIndex("idx_accounts_company_type", false, "`company`, `type`", "")
	col.AddIndex("idx_accounts_company_subtype", false, "`company`, `subtype`", "")
	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("create accounts collection: %w", err)
	}

	// Parent is a self-relation, so the collection id has to exist first.
	col.Fields.Add(singleRelation("parent", col.Id, false))
	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("add accounts parent relation: %w", err)
	}
	return col, nil
}

func createJournalEntriesCollection(txApp core.App, companies, users *core.Collection) (*core.Collection, error) {
	col := core.NewBaseCollection("journal_entries")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		&core.TextField{Name: "entry_no", Required: true, Max: 40},
		&core.TextField{Name: "entry_date", Required: true, Max: 10, Pattern: isoDatePattern},
		&core.TextField{Name: "memo", Max: longTextMax},
		&core.SelectField{Name: "source_kind", Values: postingSourceKinds, MaxSelect: 1},
		&core.NumberField{
			Name:    "source_public_id",
			OnlyInt: true,
			Min:     numberLimit(0),
			Max:     numberLimit(maxSafeNumber),
		},
		&core.BoolField{Name: "has_source_public_id"},
		&core.BoolField{Name: "is_posted"},
		&core.DateField{Name: "posted_at"},
		singleRelation("posted_by_user", users.Id, false),
		&core.DateField{Name: "voided_at"},
		singleRelation("voided_by_user", users.Id, false),
		&core.TextField{Name: "source_external_id", Max: 255},
		&core.NumberField{
			Name:     "revision",
			Required: true,
			OnlyInt:  true,
			Min:      numberLimit(1),
			Max:      numberLimit(maxSafeNumber),
		},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_journal_entries_public_id", true, "`public_id`", "")
	col.AddIndex("idx_journal_entries_company_public_id", false, "`company`, `public_id`", "")
	col.AddIndex("idx_journal_entries_company_entry_no", true, "`company`, `entry_no`", "")
	col.AddIndex("idx_journal_entries_company_source_external", true, "`company`, `source_external_id`", "`source_external_id` != ''")
	col.AddIndex("idx_journal_entries_company_entry_date", false, "`company`, `entry_date`", "")
	col.AddIndex("idx_journal_entries_company_source", false, "`company`, `source_kind`, `source_public_id`", "")
	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("create journal_entries collection: %w", err)
	}

	// Reversal links are self-relations and are added after the collection exists.
	col.Fields.Add(
		singleRelation("reversed_by_entry", col.Id, false),
		singleRelation("reverses_entry", col.Id, false),
	)
	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("add journal_entries reversal relations: %w", err)
	}
	return col, nil
}

func createJournalLinesCollection(txApp core.App, companies, journals, accounts *core.Collection) error {
	col := core.NewBaseCollection("journal_lines")
	col.Fields.Add(
		publicIDField(),
		singleRelation("journal_entry", journals.Id, true),
		singleRelation("account", accounts.Id, true),
		singleRelation("company", companies.Id, true),
		centsField("debit_cents", false),
		centsField("credit_cents", false),
		&core.TextField{Name: "memo", Max: longTextMax},
		&core.NumberField{
			Name:    "line_order",
			OnlyInt: true,
			Min:     numberLimit(0),
			Max:     numberLimit(65535),
		},
		&core.DateField{Name: "cleared_at"},
		&core.BoolField{Name: "is_posted"},
		&core.TextField{Name: "entry_date", Max: 10, Pattern: isoDatePattern},
		&core.TextField{Name: "currency_code", Max: 3},
		&core.TextField{Name: "fx_rate", Max: 20, Pattern: decimalRatePattern},
		centsField("foreign_debit_cents", false),
		centsField("foreign_credit_cents", false),
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_journal_lines_public_id", true, "`public_id`", "")
	col.AddIndex("idx_journal_lines_account_entry", false, "`account`, `journal_entry`", "")
	col.AddIndex("idx_journal_lines_company_entry_order", false, "`company`, `journal_entry`, `line_order`, `public_id`", "")
	col.AddIndex("idx_journal_lines_company_account_posted_date", false, "`company`, `account`, `is_posted`, `entry_date`", "")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create journal_lines collection: %w", err)
	}
	return nil
}

func createSequencesCollection(txApp core.App) error {
	col := core.NewBaseCollection("ll_sequences")
	col.Fields.Add(
		&core.TextField{Name: "scope", Required: true, Max: 120},
		&core.NumberField{
			Name:    "value",
			OnlyInt: true,
			Min:     numberLimit(0),
			Max:     numberLimit(maxSafeNumber),
		},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	// The unique scope index is also the lookup index.
	col.AddIndex("idx_ll_sequences_scope", true, "`scope`", "")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create ll_sequences collection: %w", err)
	}
	return nil
}

func createCommandResultsCollection(txApp core.App, companies *core.Collection) error {
	col := core.NewBaseCollection("ll_command_results")
	col.Fields.Add(
		singleRelation("company", companies.Id, true),
		&core.TextField{Name: "actor_id", Required: true, Max: 64},
		&core.TextField{Name: "operation", Required: true, Max: 80},
		&core.TextField{Name: "key", Required: true, Max: 128},
		&core.TextField{Name: "request_hash", Required: true, Max: 128},
		&core.JSONField{Name: "result", MaxSize: jsonPayloadMax},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	// operation is the action dimension of the company/actor/action/key key.
	col.AddIndex("idx_ll_command_results_scope", true, "`company`, `actor_id`, `operation`, `key`", "")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create ll_command_results collection: %w", err)
	}
	return nil
}

func createOutboxCollection(txApp core.App, companies *core.Collection) error {
	col := core.NewBaseCollection("ll_outbox")
	col.Fields.Add(
		singleRelation("company", companies.Id, true),
		&core.TextField{Name: "kind", Required: true, Max: 80},
		&core.TextField{Name: "dedupe_key", Required: true, Max: 255},
		&core.JSONField{Name: "payload", MaxSize: jsonPayloadMax},
		&core.SelectField{Name: "state", Values: outboxStates, MaxSelect: 1},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_ll_outbox_dedupe_key", true, "`dedupe_key`", "")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create ll_outbox collection: %w", err)
	}
	return nil
}
