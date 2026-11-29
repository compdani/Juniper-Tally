package backup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/compdani/lineledger/internal/bankstatement"
)

var resourceTables = map[string]string{
	"account": "accounts", "asset": "assets", "asset_category": "asset_categories",
	"attachment": "attachments", "bank_import_profile": "bank_import_profiles",
	"bank_reconciliation": "bank_reconciliations", "bank_rule": "bank_rules",
	"bank_statement_import": "bank_statement_imports", "bank_statement_line": "bank_statement_lines",
	"bill": "bills", "bill_payment": "bill_payments", "budget": "budgets",
	"cheque": "cheques", "class": "classifications", "classification": "classifications",
	"company": "companies", "company_currency": "company_currencies", "contact": "contacts",
	"credit_memo": "credit_memos", "customer_receipt": "customer_receipts",
	"data_migration_run": "data_migration_runs", "deposit": "deposits", "document_folder": "document_folders", "inbox_item": "inbox_items", "donation": "donations",
	"employee_payroll_profile": "employee_payroll_profiles", "estimate": "estimates",
	"exchange_rate": "exchange_rates", "expense": "expenses", "form_style": "form_styles",
	"fund": "funds", "grant": "grants", "grant_recognition": "grant_recognitions",
	"invoice": "invoices", "invoice_template": "invoice_templates", "item": "items",
	"item_category": "item_categories", "journal_entry": "journal_entries", "journal_line": "journal_lines",
	"journal_entry_template": "journal_entry_templates", "location": "locations",
	"member": "members", "membership_level": "membership_levels",
	"opening_balance": "opening_balance_states", "opening_balance_state": "opening_balance_states",
	"payment_method": "payment_methods", "payment_term": "payment_terms", "pay_run": "pay_runs",
	"pay_run_item": "pay_run_items", "payroll_cheque": "payroll_cheques", "payroll_schedule": "payroll_schedules",
	"purchase_order": "purchase_orders", "recurring_document": "recurring_documents",
	"recurring_journal_entry": "recurring_journal_entries", "sales_order": "sales_orders",
	"sales_receipt": "sales_receipts", "stock_adjustment": "stock_adjustments",
	"stock_layer": "stock_layers", "stock_movement": "stock_movements",
	"tax_agency": "tax_agencies", "tax_code": "tax_codes", "tax_return": "tax_returns",
	"tax_return_payment": "tax_return_payments", "time_entry": "time_entries",
	"time_off_policy": "time_off_policies", "time_off_request": "time_off_requests",
	"transfer": "transfers", "vendor_credit": "vendor_credits",
}

var publicKeyTables = map[string]string{
	"account": "accounts", "terms": "payment_terms", "default_terms": "payment_terms", "entry": "journal_entries",
	"journal": "journal_entries", "reversal": "journal_entries", "original_entry": "journal_entries",
	"reversal_journal_entry": "journal_entries", "reversal_record": "journal_entries", "original_record": "journal_entries",
	"source_import": "bank_statement_imports", "marked_journal_line": "journal_lines", "confirmed_line": "journal_lines",
	"bank_journal_line": "journal_lines", "contra_journal_line": "journal_lines", "before": "journal_lines", "after": "journal_lines",
	"refunded_receipt": "customer_receipts", "payee_contact": "contacts", "agency": "tax_agencies",
	"run": "data_migration_runs", "tier": "reminder_tiers", "account_record": "accounts",
	"customer": "contacts", "vendor": "contacts", "employee": "contacts",
	"line": "journal_lines", "marked_line": "journal_lines", "excluded_journal_line": "journal_lines",
	"reconciliation": "bank_reconciliations", "secondary_tax_code": "tax_codes",
	"service_charge_entry": "journal_entries", "interest_earned_entry": "journal_entries",
	"service_charge_reversal": "journal_entries", "interest_earned_reversal": "journal_entries",
	"adjustment_journal_entry": "journal_entries", "reversal_entry": "journal_entries",
	"purchase_tax_code": "tax_codes", "sales_tax_code": "tax_codes", "policy": "time_off_policies",
	"payroll_profile": "employee_payroll_profiles", "profile": "employee_payroll_profiles",
}

type remapper struct {
	oldCompany   string
	newCompany   string
	importer     string
	ids          map[string]map[string]string
	public       map[string]map[string]int64
	allIDs       map[string]string
	recordPublic map[string]int64
	users        map[string]string
	// skippedMembers are new IDs of memberships that are not restored.
	skippedMembers map[string]bool
}

func (m *remapper) restoredMember(id string) bool {
	if id == "" || m.skippedMembers[id] {
		return false
	}
	for _, restored := range m.ids["company_members"] {
		if restored == id {
			return true
		}
	}
	return false
}

func (m *remapper) record(target, old string, required bool) (string, error) {
	if old == "" {
		if required {
			return "", fmt.Errorf("missing %s reference", target)
		}
		return "", nil
	}
	if target == "users" {
		if id := m.users[old]; id != "" {
			return id, nil
		}
		return m.importer, nil
	}
	if id := m.ids[target][old]; id != "" {
		return id, nil
	}
	return "", fmt.Errorf("unresolved %s reference in backup", target)
}

func (m *remapper) publicID(target string, old any) (int64, error) {
	id := m.public[target][numberString(old)]
	if id == 0 {
		return 0, fmt.Errorf("unresolved %s public ID in backup", target)
	}
	return id, nil
}

func numberString(v any) string {
	if n, ok := v.(json.Number); ok {
		if i, err := n.Int64(); err == nil && i > 0 {
			return strconv.FormatInt(i, 10)
		}
		return ""
	}
	return asString(v)
}

func positiveNumber(v any) bool {
	_, ok := v.(json.Number)
	return ok && numberString(v) != ""
}

func (m *remapper) historicalID(target, old string) string {
	if id := m.ids[target][old]; id != "" {
		return id
	}
	if id := m.allIDs[old]; target == "" && id != "" {
		return id
	}
	raw := sha256.Sum256([]byte(m.newCompany + "\x00" + target + "\x00" + old))
	return hex.EncodeToString(raw[:])[:15]
}

func (m *remapper) changeRow(t table, r row) error {
	if t.name == "ll_sequences" {
		scope := asString(r["scope"])
		switch {
		case scope == "journal:"+m.oldCompany, scope == "stock_adjustments.no:"+m.oldCompany,
			strings.HasPrefix(scope, "company:"+m.oldCompany+":"):
			r["scope"] = strings.Replace(scope, ":"+m.oldCompany, ":"+m.newCompany, 1)
		default:
			return fmt.Errorf("invalid company sequence scope")
		}
	}
	if t.name == "companies" && r["id"] != m.oldCompany || r["company"] != nil && r["company"] != m.oldCompany {
		return fmt.Errorf("backup row claims a different company")
	}
	oldID := asString(r["id"])
	oldAccount := asString(r["account"])
	r["id"] = m.ids[t.name][oldID]
	for _, f := range t.columns {
		if strings.HasPrefix(f.kind, "r/") {
			parts := strings.Split(f.kind, "/")
			id, err := m.record(parts[1], asString(r[f.name]), f.name == "company" || t.name == "budget_lines" && f.name == "budget")
			if err != nil {
				return fmt.Errorf("%s.%s: %w", t.name, f.name, err)
			}
			r[f.name] = id
		}
		if f.kind == "json" {
			context := t.name + "." + f.name
			target := ""
			switch context {
			case "bank_reconciliations.marked_line_ids", "tax_returns.excluded_journal_lines":
				target = "journal_lines"
			case "tax_returns.return_line_snapshot":
				target = "journal_lines"
			case "ll_audit_rows.payload":
				target = resourceTables[asString(r["resource_type"])]
			}
			v, err := m.jsonValue(r[f.name], target, context, context == "ll_audit_rows.payload" || context == "data_migration_runs.step_results")
			if err != nil {
				return fmt.Errorf("%s: %w", context, err)
			}
			r[f.name] = v
		}
	}
	if r["public_id"] != nil {
		r["public_id"] = m.public[t.name][numberString(r["public_id"])]
	}
	switch t.name {
	case "journal_entries":
		if r["has_source_public_id"] == true {
			id, err := m.publicID(resourceTables[asString(r["source_kind"])], r["source_public_id"])
			if err != nil {
				return err
			}
			r["source_public_id"] = id
		}
		if raw := asString(r["source_external_id"]); strings.HasPrefix(raw, "asset_dep:") {
			parts := strings.Split(raw, ":")
			if len(parts) != 3 {
				return fmt.Errorf("invalid depreciation source")
			}
			parts[1] = m.historicalID("assets", parts[1])
			r["source_external_id"] = strings.Join(parts, ":")
		}
	case "stock_layers", "stock_movements":
		if raw := asString(r["source_id"]); raw != "" {
			target := resourceTables[asString(r["source_kind"])]
			if validID(raw) {
				r["source_id"] = m.historicalID(target, raw)
			} else if id := m.public[target][raw]; id > 0 {
				r["source_id"] = strconv.FormatInt(id, 10)
			}
		}
	case "bank_statement_lines":
		amount, err := numberInt(r["amount_cents"])
		if err != nil {
			return err
		}
		account := m.recordPublic[oldAccount]
		if account == 0 {
			return fmt.Errorf("bank statement line has no remapped account")
		}
		r["fingerprint"] = bankstatement.Fingerprint(account, asString(r["txn_date"]), amount, asString(r["description"]), asString(r["external_id"]))
	case "ll_recurring_occurrences":
		target := asString(r["schedule_kind"])
		if target != "recurring_documents" && target != "recurring_journal_entries" {
			return fmt.Errorf("invalid recurring schedule kind")
		}
		r["schedule_id"] = m.historicalID(target, asString(r["schedule_id"]))
	case "attachments":
		id, err := m.publicID(resourceTables[asString(r["attachable_type"])], r["attachable_id"])
		if err != nil {
			return err
		}
		r["attachable_id"] = id
		r["disk"] = ""
	case "ll_audit_rows":
		if old := asString(r["actor_id"]); old != "" {
			if r["actor_collection"] == "users" {
				mapped, _ := m.record("users", old, false)
				r["actor_id"] = mapped
			} else {
				return fmt.Errorf("invalid audit actor in backup")
			}
		}
		if old := asString(r["resource_id"]); old != "" {
			target := resourceTables[asString(r["resource_type"])]
			if validID(old) {
				r["resource_id"] = m.historicalID(target, old)
			} else if id := m.public[target][old]; id > 0 {
				r["resource_id"] = strconv.FormatInt(id, 10)
			}
		}
	case "document_folders":
		// Sharing follows the memberships that are restored. A dropped creator
		// leaves the folder to owners and admins, as in Laravel.
		if m.skippedMembers[asString(r["created_by_member"])] {
			r["created_by_member"] = ""
		}
		viewers := []any{}
		if list, ok := r["viewer_members"].([]any); ok {
			for _, id := range list {
				if id := asString(id); m.restoredMember(id) {
					viewers = append(viewers, id)
				}
			}
		}
		r["viewer_members"] = viewers
	case "inbox_items":
		if old := numberString(r["promoted_document_id"]); old != "" {
			kind := asString(r["promoted_document_type"])
			target := map[string]string{"bill": "bills", "reimbursement": "bills", "expense": "expenses", "bank": "expenses"}[kind]
			id, err := m.publicID(target, old)
			if err != nil {
				return err
			}
			r["promoted_document_id"] = id
		}
		// Reading starts again only when someone asks for it.
		if status := r["status"]; status == "pending" || status == "processing" {
			r["status"] = "needs_review"
		}
	case "report_email_schedules":
		if old := asString(r["group"]); old != "" {
			r["group"] = m.historicalID("memorized_report_groups", old)
		}
		// A destination owner must explicitly enable outbound delivery.
		r["is_active"] = false
		r["paused_reason"] = "Review recipients after restoring the company."
	}
	return nil
}

func (m *remapper) jsonValue(value any, target, field string, historical bool) (any, error) {
	switch v := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(v))
		for key, child := range v {
			if secretJSONKey(key) {
				return nil, fmt.Errorf("backup JSON contains a credential field")
			}
			next := jsonTarget(key, target, field, v)
			if field == "data_migration_runs.step_results" && key == "job_id" {
				continue
			}
			mapped, err := m.jsonValue(child, next, field, historical)
			if err != nil {
				return nil, err
			}
			newKey := key
			if id := m.allIDs[key]; id != "" {
				newKey = id
			}
			result[newKey] = mapped
		}
		return result, nil
	case []any:
		for i, child := range v {
			mapped, err := m.jsonValue(child, target, field, historical)
			if err != nil {
				return nil, err
			}
			v[i] = mapped
		}
	case string:
		if target != "" {
			if id := m.ids[target][v]; id != "" {
				return id, nil
			}
		} else if id := m.allIDs[v]; id != "" {
			return id, nil
		}
		if id := m.users[v]; id != "" {
			return id, nil
		}
		if target != "" && validID(v) && historical {
			return m.historicalID(target, v), nil
		}
		if target != "" && m.public[target][v] > 0 {
			return strconv.FormatInt(m.public[target][v], 10), nil
		}
	case json.Number:
		if id := m.public[target][numberString(v)]; id > 0 {
			return id, nil
		}
		if !historical && target != "" && positiveNumber(v) {
			return nil, fmt.Errorf("unresolved %s JSON reference", target)
		}
	}
	return value, nil
}

func jsonTarget(key, context, field string, obj map[string]any) string {
	if strings.HasPrefix(field, "memorized_reports.") || strings.HasPrefix(field, "report_packages.") || field == "report_sections.settings" {
		switch key {
		case "account", "accounts":
			return "accounts"
		case "contact", "rep":
			return "contacts"
		case "agency":
			return "tax_agencies"
		case "item", "class", "location", "fund", "budget":
			return resourceTables[key]
		}
	}
	switch key {
	case "lines":
		switch context {
		case "invoices":
			return "invoice_lines"
		case "bills":
			return "bill_lines"
		case "journal_entries":
			return "journal_lines"
		case "stock_adjustments":
			return "stock_adjustment_lines"
		case "deposits":
			return "deposit_lines"
		case "cheques":
			return "cheque_lines"
		case "sales_receipts":
			return "sales_receipt_lines"
		case "vendor_credits":
			return "vendor_credit_lines"
		}
		return context
	case "id", "public_id", "record_id", "before", "after":
		return context
	case "source_id", "source_public_id", "document_id":
		for _, kind := range []string{"source_kind", "source_type", "document_type", "document_kind", "type"} {
			if table := resourceTables[asString(obj[kind])]; table != "" {
				return table
			}
		}
	}
	switch key {
	case "parent_id", "target_id":
		return context
	case "profile_id":
		if context == "bank_statement_imports" {
			return "bank_import_profiles"
		}
	case "source_id", "document_id":
		return context
	}

	stem := strings.TrimSuffix(strings.TrimSuffix(key, "_ids"), "_id")
	if stem == key {
		return ""
	}
	if table := publicKeyTables[stem]; table != "" {
		return table
	}
	if strings.HasSuffix(stem, "_account") {
		return "accounts"
	}
	if strings.HasSuffix(stem, "_tax_code") {
		return "tax_codes"
	}
	return resourceTables[stem]
}
