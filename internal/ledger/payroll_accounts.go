package ledger

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"github.com/compdani/lineledger/internal/audit"
)

// payrollAccountDefault is one account payroll posts to when nothing else is
// chosen. The usual number doubles as the role stored in accounts.payroll_roles.
type payrollAccountDefault struct {
	code, name string
	// words identify an account the user already keeps for this purpose. An
	// account that only shares the number is never used.
	words []string
}

var payrollAccountDefaults = []payrollAccountDefault{
	{"6200", "Wages & Salaries Expense", []string{"wage", "salar", "payroll"}},
	{"6210", "Employer Payroll Tax Expense", []string{"payroll", "employer"}},
	{"6230", "Vacation Pay Expense", []string{"vacation", "time off"}},
	{"6260", "Employer Benefit Contributions Expense", []string{"benefit", "employer"}},
	{"2420", "Payroll Tax Payable", []string{"payroll", "withh"}},
	{"2430", "Vacation Payable", []string{"vacation", "time off"}},
	{"2435", "Banked Time Payable", []string{"banked"}},
	{"2440", "Net Pay Clearing", []string{"net pay", "payroll", "wages"}},
	{"2460", "Garnishments Payable", []string{"garnish"}},
	{"2470", "Employee Benefits Payable", []string{"benefit", "deduction"}},
}

func payrollAccountDefaultFor(role string) (payrollAccountDefault, bool) {
	i := slices.IndexFunc(payrollAccountDefaults, func(spec payrollAccountDefault) bool { return spec.code == role })
	if i < 0 {
		return payrollAccountDefault{}, false
	}
	return payrollAccountDefaults[i], true
}

func (d payrollAccountDefault) subtype() string {
	if d.code[0] == '6' {
		return "expense"
	}
	return "current_liability"
}

func (d payrollAccountDefault) accountType() string {
	accountType, _, _ := accountClassForSubtype(d.subtype())
	return accountType
}

// describes reports whether the account is kept for this payroll purpose,
// judged by its kind and name.
func (d payrollAccountDefault) describes(subtype, name string, system bool) bool {
	accountType, _, _ := accountClassForSubtype(subtype)
	if accountType != d.accountType() || (accountType == "liability" && subtype != d.subtype()) {
		return false
	}
	name = strings.ToLower(name)
	return system || slices.ContainsFunc(d.words, func(word string) bool { return strings.Contains(name, word) })
}

// payrollAccountInTx resolves one payroll posting account: the chosen account,
// or the company's default for the role when id is 0.
func payrollAccountInTx(app core.App, companyID string, id int64, role string) (*core.Record, error) {
	if id > 0 {
		account, err := findCompanyAccount(app, companyID, id)
		if err != nil || accountDeleted(account) || !account.GetBool("is_active") {
			return nil, fmt.Errorf("%w: active payroll account %s is required", ErrInvalidDocument, role)
		}
		return account, nil
	}
	spec, ok := payrollAccountDefaultFor(role)
	if !ok {
		return nil, fmt.Errorf("%w: unknown payroll account %s", ErrInvalidDocument, role)
	}
	account, _, err := ensurePayrollAccount(app, companyID, spec)
	if err != nil {
		return nil, err
	}
	if !account.GetBool("is_active") {
		return nil, fmt.Errorf("%w: payroll account %s %s is inactive, reactivate it first", ErrInvalidDocument,
			account.GetString("code"), account.GetString("name"))
	}
	return account, nil
}

// ensurePayrollAccount returns the company's account for one payroll role. It
// prefers the marked account, then an account with the usual number that is
// clearly meant for payroll, and otherwise creates one under a free number.
func ensurePayrollAccount(tx core.App, companyID string, spec payrollAccountDefault) (*core.Record, bool, error) {
	marked, err := tx.FindRecordsByFilter(CollectionAccounts,
		"company = {:company} && payroll_roles != '' && deleted_at = '' && type = {:type}", "public_id", 0, 0,
		dbx.Params{"company": companyID, "type": spec.accountType()})
	if err != nil {
		return nil, false, err
	}
	for _, account := range marked {
		if slices.Contains(payrollRoles(account), spec.code) {
			return account, false, nil
		}
	}

	code := spec.code
	existing, err := tx.FindFirstRecordByFilter(CollectionAccounts, "company = {:company} && code = {:code}",
		dbx.Params{"company": companyID, "code": code})
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return nil, false, err
	case !accountDeleted(existing) && spec.describes(existing.GetString("subtype"), existing.GetString("name"), existing.GetBool("is_system")):
		addPayrollRoles(existing, spec.code)
		if err := tx.Save(existing); err != nil {
			return nil, false, fmt.Errorf("mark payroll account %s: %w", code, err)
		}
		return existing, false, nil
	default:
		if code, err = freePayrollAccountCode(tx, companyID, spec.code); err != nil {
			return nil, false, err
		}
	}

	col, err := tx.FindCollectionByNameOrId(CollectionAccounts)
	if err != nil {
		return nil, false, err
	}
	id, err := NextSequence(tx, SequenceScopePublicAccounts)
	if err != nil {
		return nil, false, err
	}
	accountType, normal, _ := accountClassForSubtype(spec.subtype())
	account := core.NewRecord(col)
	account.Set("public_id", id)
	account.Set("company", companyID)
	account.Set("code", code)
	account.Set("name", spec.name)
	account.Set("subtype", spec.subtype())
	account.Set("type", accountType)
	account.Set("normal_balance", normal)
	account.Set("is_active", true)
	account.Set("is_system", spec.code < "2450" || spec.subtype() == "expense")
	addPayrollRoles(account, spec.code)
	if err := tx.Save(account); err != nil {
		return nil, false, err
	}
	if err := audit.Append(tx, audit.Event{
		CompanyID: companyID, ActorCollection: "system", ActorID: "payroll",
		Action: auditActionAccountCreated, ResourceType: auditResourceAccount, ResourceID: account.Id,
		Payload: map[string]any{"attributes": AuditModelAttributes(account)},
	}); err != nil {
		return nil, false, err
	}
	return account, true, nil
}

// freePayrollAccountCode returns the first unused number after the usual one,
// leaving the other payroll numbers alone. Deleted accounts keep their number.
func freePayrollAccountCode(tx core.App, companyID, code string) (string, error) {
	start, err := strconv.Atoi(code)
	if err != nil {
		return "", err
	}
	for number := start + 1; number < start+100; number++ {
		candidate := strconv.Itoa(number)
		if _, reserved := payrollAccountDefaultFor(candidate); reserved {
			continue
		}
		taken, err := accountCodeTaken(tx, companyID, candidate, "")
		if err != nil {
			return "", err
		}
		if !taken {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%w: no free account number near %s for payroll", ErrInvalidDocument, code)
}

func payrollRoles(account *core.Record) []string {
	return strings.Fields(account.GetString("payroll_roles"))
}

func addPayrollRoles(account *core.Record, roles ...string) {
	all := append(payrollRoles(account), roles...)
	slices.Sort(all)
	account.Set("payroll_roles", strings.Join(slices.Compact(all), " "))
}

// BackfillPayrollAccounts implements the operator-only payroll account backfill.
func BackfillPayrollAccounts(ctx context.Context, app core.App, companyID string) (int, error) {
	var created int
	err := app.RunInTransaction(func(tx core.App) error {
		created = 0
		if _, err := tx.FindRecordById("companies", companyID); err != nil {
			return err
		}
		for _, spec := range payrollAccountDefaults {
			if err := ctx.Err(); err != nil {
				return err
			}
			_, isNew, err := ensurePayrollAccount(tx, companyID, spec)
			if err != nil {
				return err
			}
			if isNew {
				created++
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return created, nil
}

func payrollBankAccount(app core.App, company string, id int64) (*core.Record, error) {
	bank, err := findCompanyAccount(app, company, id)
	if err != nil || bank == nil || bank.GetString("subtype") != "bank" || !bank.GetBool("is_active") {
		return nil, fmt.Errorf("%w: an active company bank account is required", ErrInvalidDocument)
	}
	return bank, nil
}

// PayrollMispost is one account that pay runs posted to only because it had
// the number payroll expected.
type PayrollMispost struct {
	AccountID   int64  `db:"public_id"`
	Code        string `db:"code"`
	Name        string `db:"name"`
	Expected    string `db:"-"`
	Runs        int    `db:"runs"`
	DebitCents  Cents  `db:"debit_cents"`
	CreditCents Cents  `db:"credit_cents"`
}

// FindPayrollMisposts lists accounts that share a payroll number but not its
// purpose and carry pay run postings. Earlier versions chose them by number. An
// account someone picked on purpose, such as an employee's own wage account,
// can be listed too, so this reports and never repairs.
func FindPayrollMisposts(ctx context.Context, app core.App, companyID string) ([]PayrollMispost, error) {
	var out []PayrollMispost
	for _, spec := range payrollAccountDefaults {
		var row struct {
			PayrollMispost
			Subtype string `db:"subtype"`
			System  bool   `db:"is_system"`
			Roles   string `db:"payroll_roles"`
		}
		err := app.DB().NewQuery(`
			SELECT a.public_id, a.code, a.name, a.subtype, a.is_system, a.payroll_roles,
			       COUNT(DISTINCT r.id) AS runs,
			       COALESCE(SUM(l.debit_cents), 0) AS debit_cents,
			       COALESCE(SUM(l.credit_cents), 0) AS credit_cents
			FROM accounts a
			JOIN journal_lines l ON l.account = a.id AND l.company = a.company AND l.is_posted = 1
			JOIN pay_runs r ON r.journal_entry = l.journal_entry AND r.company = a.company AND r.status IN ('posted', 'paid')
			WHERE a.company = {:company} AND a.code = {:code}
			GROUP BY a.id`).WithContext(ctx).
			Bind(dbx.Params{"company": companyID, "code": spec.code}).One(&row)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if slices.Contains(strings.Fields(row.Roles), spec.code) || spec.describes(row.Subtype, row.Name, row.System) {
			continue
		}
		row.Expected = spec.name
		out = append(out, row.PayrollMispost)
	}
	return out, nil
}
