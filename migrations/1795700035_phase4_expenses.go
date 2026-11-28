package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// expenseStatuses mirror App\Enums\ExpenseStatus.
var expenseStatuses = []string{
	"draft",
	"posted",
	"void",
}

func init() {
	m.Register(func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return fmt.Errorf("find companies collection: %w", err)
		}
		accounts, err := txApp.FindCollectionByNameOrId("accounts")
		if err != nil {
			return fmt.Errorf("find accounts collection: %w", err)
		}
		paymentMethods, err := txApp.FindCollectionByNameOrId("payment_methods")
		if err != nil {
			return fmt.Errorf("find payment_methods collection: %w", err)
		}
		contacts, err := txApp.FindCollectionByNameOrId("contacts")
		if err != nil {
			return fmt.Errorf("find contacts collection: %w", err)
		}
		users, err := txApp.FindCollectionByNameOrId("users")
		if err != nil {
			return fmt.Errorf("find users collection: %w", err)
		}
		journalEntries, err := txApp.FindCollectionByNameOrId("journal_entries")
		if err != nil {
			return fmt.Errorf("find journal_entries collection: %w", err)
		}
		taxCodes, err := txApp.FindCollectionByNameOrId("tax_codes")
		if err != nil {
			return fmt.Errorf("find tax_codes collection: %w", err)
		}

		expenses, err := createExpensesCollection(
			txApp,
			companies,
			accounts,
			paymentMethods,
			contacts,
			users,
			journalEntries,
		)
		if err != nil {
			return err
		}

		if err := createExpenseLinesCollection(
			txApp,
			companies,
			expenses,
			accounts,
			taxCodes,
		); err != nil {
			return err
		}

		return nil
	}, func(txApp core.App) error {
		for _, name := range []string{
			"expense_lines",
			"expenses",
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

func createExpensesCollection(
	txApp core.App,
	companies, accounts, paymentMethods, contacts, users, journalEntries *core.Collection,
) (*core.Collection, error) {
	// Locked collection: every List/View/Create/Update/Delete rule stays nil.
	// Server-side Go services in internal/ledger own all reads and mutations.
	// Company cascade matches Laravel expenses.company_id; payment_account is
	// required and non-cascading (restrictOnDelete); optional relations stay
	// non-cascading (nullOnDelete equivalent).
	company := singleRelation("company", companies.Id, true)
	company.CascadeDelete = true

	col := core.NewBaseCollection("expenses")
	col.Fields.Add(
		publicIDField(),
		company,
		singleRelation("payment_account", accounts.Id, true),
		singleRelation("payment_method", paymentMethods.Id, false),
		&core.TextField{Name: "reference", Max: 120},
		&core.TextField{Name: "expense_date", Required: true, Max: 10, Pattern: isoDatePattern},
		singleRelation("payee_contact", contacts.Id, false),
		&core.TextField{Name: "payee_name", Required: true, Max: 255},
		&core.TextField{Name: "memo", Max: longTextMax},
		centsField("amount_cents", true),
		&core.TextField{Name: "currency_code", Max: 3},
		&core.TextField{Name: "fx_rate", Max: 20, Pattern: decimalRatePattern},
		&core.BoolField{Name: "has_home_amount_cents"},
		centsField("home_amount_cents", true),
		&core.SelectField{Name: "status", Values: expenseStatuses, Required: true, MaxSelect: 1},
		&core.DateField{Name: "posted_at"},
		singleRelation("posted_by_user", users.Id, false),
		&core.DateField{Name: "voided_at"},
		singleRelation("voided_by_user", users.Id, false),
		singleRelation("journal_entry", journalEntries.Id, false),
		&core.DateField{Name: "deleted_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)

	col.AddIndex("idx_expenses_public_id", true, "`public_id`", "")
	col.AddIndex("idx_expenses_company_public_id", false, "`company`, `public_id`", "")
	col.AddIndex("idx_expenses_company_date", false, "`company`, `expense_date`", "")
	col.AddIndex("idx_expenses_company_status", false, "`company`, `status`", "")
	col.AddIndex("idx_expenses_company_payment_method", false, "`company`, `payment_method`", "`payment_method` != ''")
	col.AddIndex("idx_expenses_company_journal", false, "`company`, `journal_entry`", "`journal_entry` != ''")
	col.AddIndex("idx_expenses_company_payee", false, "`company`, `payee_contact`", "`payee_contact` != ''")

	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("create expenses collection: %w", err)
	}
	return col, nil
}

func createExpenseLinesCollection(
	txApp core.App,
	companies, expenses, accounts, taxCodes *core.Collection,
) error {
	// Locked collection: every List/View/Create/Update/Delete rule stays nil.
	// Lines cascade when their parent company or expense is deleted, matching
	// Laravel's cascadeOnDelete foreign keys. Account is required and
	// non-cascading (restrictOnDelete); tax code relations stay optional and
	// non-cascading (nullOnDelete equivalent). Boolean presence flags preserve
	// explicit zero tax overrides separately from unset overrides.
	company := singleRelation("company", companies.Id, true)
	company.CascadeDelete = true

	expense := singleRelation("expense", expenses.Id, true)
	expense.CascadeDelete = true

	col := core.NewBaseCollection("expense_lines")
	col.Fields.Add(
		publicIDField(),
		company,
		expense,
		singleRelation("account", accounts.Id, true),
		&core.TextField{Name: "description", Max: longTextMax},
		centsField("amount_cents", true),
		singleRelation("tax_code", taxCodes.Id, false),
		centsField("tax_cents", true),
		&core.BoolField{Name: "has_tax_override"},
		centsField("tax_override_cents", true),
		singleRelation("secondary_tax_code", taxCodes.Id, false),
		centsField("secondary_tax_cents", true),
		&core.BoolField{Name: "has_secondary_tax_override"},
		centsField("secondary_tax_override_cents", true),
		&core.NumberField{
			Name:    "line_order",
			OnlyInt: true,
			Min:     numberLimit(0),
			Max:     numberLimit(65535),
		},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)

	col.AddIndex("idx_expense_lines_public_id", true, "`public_id`", "")
	col.AddIndex("idx_expense_lines_company_public_id", false, "`company`, `public_id`", "")
	col.AddIndex("idx_expense_lines_expense_order", false, "`expense`, `line_order`, `public_id`", "")
	col.AddIndex("idx_expense_lines_company_account", false, "`company`, `account`", "")
	col.AddIndex("idx_expense_lines_company_tax_code", false, "`company`, `tax_code`", "`tax_code` != ''")
	col.AddIndex("idx_expense_lines_company_secondary_tax_code", false, "`company`, `secondary_tax_code`", "`secondary_tax_code` != ''")

	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create expense_lines collection: %w", err)
	}
	return nil
}
