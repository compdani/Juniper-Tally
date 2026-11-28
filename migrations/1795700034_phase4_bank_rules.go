package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// bankRuleMatchTypes mirror App\Enums\BankRuleMatchType. Lower specificity
// wins a tie at the same priority: equals, merchant_key, starts_with,
// contains, regex.
var bankRuleMatchTypes = []string{
	"contains",
	"starts_with",
	"equals",
	"regex",
	"merchant_key",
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
		contacts, err := txApp.FindCollectionByNameOrId("contacts")
		if err != nil {
			return fmt.Errorf("find contacts collection: %w", err)
		}

		// Locked collection: every List/View/Create/Update/Delete rule stays nil.
		// Staff banking checks in internal/ledger own every read and mutation.
		// Company cascade matches Laravel bank_rules.company_id. The category
		// relation is required and non-cascading (restrictOnDelete). The payee
		// relation is optional and non-cascading (nullOnDelete). is_active's
		// Laravel default is true, but BoolField's zero is false, so creates
		// set true when the caller omits it.
		company := singleRelation("company", companies.Id, true)
		company.CascadeDelete = true

		col := core.NewBaseCollection("bank_rules")
		col.Fields.Add(
			publicIDField(),
			company,
			&core.TextField{Name: "name", Required: true, Max: 255},
			&core.SelectField{Name: "match_type", Values: bankRuleMatchTypes, Required: true, MaxSelect: 1},
			&core.TextField{Name: "match_pattern", Required: true, Max: 255},
			singleRelation("action_account", accounts.Id, true),
			singleRelation("action_contact", contacts.Id, false),
			&core.BoolField{Name: "is_active"},
			&core.NumberField{
				Name:    "priority",
				OnlyInt: true,
				Min:     numberLimit(0),
				Max:     numberLimit(maxSafeNumber),
			},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)

		col.AddIndex("idx_bank_rules_public_id", true, "`public_id`", "")
		col.AddIndex("idx_bank_rules_company_public_id", false, "`company`, `public_id`", "")
		col.AddIndex("idx_bank_rules_company_active_priority", false, "`company`, `is_active`, `priority`", "")

		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("create bank_rules collection: %w", err)
		}
		return nil
	}, func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("bank_rules")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("find bank_rules collection: %w", err)
		}
		if err := txApp.Delete(col); err != nil {
			return fmt.Errorf("delete bank_rules collection: %w", err)
		}
		return nil
	})
}
