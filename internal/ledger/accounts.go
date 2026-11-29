package ledger

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"

	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/audit"
	"github.com/compdani/lineledger/internal/auth"
)

const (
	maxAccountCodeRunes  = 20
	maxAccountNameRunes  = 255
	maxAccountParentHops = 128

	auditActionAccountCreated = "account.created"
	auditActionAccountUpdated = "account.updated"
	auditResourceAccount      = "account"
)

// accountWriteAuthOptions is rechecked inside the save transaction. Staff need
// the accounting section; API keys and integrations need accounts:write.
// Setup must already be complete, matching the posting kernel.
var accountWriteAuthOptions = access.CompanyAuthOptions{
	AllowedAudiences: []access.ActorKind{
		access.ActorStaff,
		access.ActorAPIKey,
		access.ActorIntegration,
		access.ActorWorker,
	},
	AllSections:    []auth.Section{auth.SectionAccounting},
	RequiredScopes: []string{"accounts:write"},
}

// AccountInput is the transport-agnostic chart-of-accounts save command.
// ID 0 creates an account. Any other ID replaces the mutable fields of that
// account (full update, not a patch). ParentID 0 clears the parent.
//
// Active is explicit: the zero value stores an inactive account. Callers that
// want Laravel's default-on create must send true.
//
// ExpectedUpdated is the account's native updated timestamp (AccountResult.Updated).
// Creates reject a non-empty value. Updates that change anything must echo the
// current timestamp. A request that already matches the stored account succeeds
// without writing, including when ExpectedUpdated is stale or empty.
//
// System, balance, currency, cash-flow, and transfer flags are not
// accepted here. Saves preserve those stored values.
//
// DefaultTaxCodeSet reports a v1 default_tax_code_id write. The fields have no
// JSON names, so the staff account body cannot set them. Unset leaves the
// stored relation. Set with DefaultTaxCodeID 0 clears it. A positive ID is a
// tax code public id and must belong to the same company. The relation is
// optional: deleting the tax code clears it.
type AccountInput struct {
	ID                int64  `json:"id"`
	ExpectedUpdated   string `json:"expected_updated"`
	Code              string `json:"code"`
	Name              string `json:"name"`
	Subtype           string `json:"subtype"`
	Description       string `json:"description"`
	ParentID          int64  `json:"parent_id"`
	Active            bool   `json:"active"`
	DefaultTaxCodeSet bool   `json:"-"`
	DefaultTaxCodeID  int64  `json:"-"`
}

// AccountResult is the account projection returned after a successful save.
// ID and ParentID are public numeric ids. Updated is the native timestamp
// callers send back as ExpectedUpdated.
type AccountResult struct {
	ID            int64  `json:"id"`
	ParentID      int64  `json:"parent_id"`
	Code          string `json:"code"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	Subtype       string `json:"subtype"`
	NormalBalance string `json:"normal_balance"`
	Description   string `json:"description"`
	Active        bool   `json:"active"`
	System        bool   `json:"system"`
	BalanceCents  int64  `json:"balance_cents"`
	Updated       string `json:"updated"`
}

// Sentinel errors for chart-of-accounts saves. Authorization errors from
// internal/access are returned unchanged.
var (
	ErrInvalidAccount               = errors.New("invalid account")
	ErrInvalidAccountDefaultTaxCode = fmt.Errorf("%w: default tax code was not found", ErrInvalidAccount)
	ErrAccountNotFound              = errors.New("account not found")
	ErrAccountConflict              = errors.New("account conflict")
)

type normalizedAccount struct {
	id                 int64
	expectedUpdated    string
	code               string
	name               string
	subtype            string
	description        string
	parentID           int64
	active             bool
	accountType        string
	normalBalance      string
	defaultTaxSet      bool
	defaultTaxPublicID int64
	defaultTaxRecordID string
}

// SaveAccount creates or fully updates one chart-of-accounts account.
//
// The tenant and accounting policy are authorized again inside the write
// transaction. Create allocates the public id from SequenceScopePublicAccounts.
// Type and normal balance are derived from the subtype. System accounts, and
// accounts that already have journal lines, keep their subtype, type, and
// normal balance. Parent links must stay inside the company, share the child
// type, and must not cycle. balance_cents and is_system are never taken from
// the client and are not rewritten, so an existing balance cache stays intact.
// Delete, merge, foreign currency, and the seeded catalog are out of scope.
func (s *Service) SaveAccount(ctx context.Context, actor *access.Principal, companyID string, input AccountInput) (AccountResult, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return AccountResult{}, access.ErrInvalidActor
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return AccountResult{}, err
		}
	}

	var lastErr error
	for attempt := 0; attempt < maxTxRetryAttempts; attempt++ {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return AccountResult{}, err
			}
		}

		var result AccountResult
		txErr := s.app.RunInTransaction(func(txApp core.App) error {
			var err error
			result, err = s.saveAccountInTx(txApp, actor, companyID, input)
			return err
		})
		if txErr == nil {
			return result, nil
		}
		if isBusyError(txErr) || errors.Is(txErr, errRetryableTxRace) {
			lastErr = txErr
			backoff := time.Duration(attempt%5+1) * time.Millisecond
			if ctx != nil {
				timer := time.NewTimer(backoff)
				select {
				case <-ctx.Done():
					timer.Stop()
					return AccountResult{}, ctx.Err()
				case <-timer.C:
				}
			} else {
				time.Sleep(backoff)
			}
			continue
		}
		return AccountResult{}, txErr
	}
	return AccountResult{}, fmt.Errorf("account save exhausted retries: %w", lastErr)
}

func (s *Service) saveAccountInTx(txApp core.App, actor *access.Principal, companyID string, input AccountInput) (AccountResult, error) {
	tenant, err := s.authorizer.AuthorizeInTx(txApp, actor, companyID, accountWriteAuthOptions)
	if err != nil {
		return AccountResult{}, err
	}

	norm, err := normalizeAccountInput(input)
	if err != nil {
		return AccountResult{}, err
	}
	if err := resolveDefaultTaxCode(txApp, tenant.Company.Id, &norm); err != nil {
		return AccountResult{}, err
	}
	nowUTC := time.Now().UTC()

	if norm.id == 0 {
		return createAccount(txApp, tenant, norm, nowUTC)
	}

	rec, err := findCompanyAccount(txApp, tenant.Company.Id, norm.id)
	if err != nil {
		return AccountResult{}, err
	}
	if rec == nil {
		return AccountResult{}, fmt.Errorf("%w: account %d", ErrAccountNotFound, norm.id)
	}

	parent, parentErr := resolveParentAccount(txApp, tenant.Company.Id, norm.parentID)
	locked, err := accountTypeLocked(txApp, tenant.Company.Id, rec)
	if err != nil {
		return AccountResult{}, err
	}
	if parentErr == nil && accountInputMatches(rec, parent, norm, locked) {
		return accountResult(txApp, rec)
	}
	if !accountUpdatedMatches(rec, norm.expectedUpdated) {
		return AccountResult{}, fmt.Errorf("%w: stale account update", ErrAccountConflict)
	}
	if parentErr != nil {
		return AccountResult{}, parentErr
	}
	if locked && norm.subtype != strings.TrimSpace(rec.GetString("subtype")) {
		if rec.GetBool("is_system") {
			return AccountResult{}, fmt.Errorf("%w: a system account's type cannot be changed", ErrInvalidAccount)
		}
		return AccountResult{}, fmt.Errorf("%w: an account with transactions cannot change its type", ErrInvalidAccount)
	}
	if !locked && norm.accountType != rec.GetString("type") {
		_, err := txApp.FindFirstRecordByFilter(CollectionAccounts,
			"company = {:company} && parent = {:parent} && deleted_at = '' && type != {:type}",
			dbx.Params{"company": tenant.Company.Id, "parent": rec.Id, "type": norm.accountType})
		if err == nil {
			return AccountResult{}, fmt.Errorf("%w: retyping would leave a child with a different type", ErrInvalidAccount)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return AccountResult{}, fmt.Errorf("check child account types: %w", err)
		}
	}
	if err := validateParentLink(txApp, tenant.Company.Id, rec.Id, parent, effectiveAccountType(rec, norm, locked)); err != nil {
		return AccountResult{}, err
	}
	taken, err := accountCodeTaken(txApp, tenant.Company.Id, norm.code, rec.Id)
	if err != nil {
		return AccountResult{}, err
	}
	if taken {
		return AccountResult{}, fmt.Errorf("%w: account code %q already exists", ErrAccountConflict, norm.code)
	}

	before := snapshotAccount(txApp, rec)
	original := rec.Original()
	applyAccountMutation(rec, parent, norm, locked)
	advanceAccountUpdated(rec)
	if err := txApp.Save(rec); err != nil {
		if isAccountCodeConflict(err) {
			return AccountResult{}, fmt.Errorf("%w: account code %q already exists", ErrAccountConflict, norm.code)
		}
		return AccountResult{}, fmt.Errorf("update account: %w", err)
	}
	after := snapshotAccount(txApp, rec)
	if err := writeAccountAuditRow(txApp, tenant, nowUTC, auditActionAccountUpdated, rec.Id, map[string]any{
		"before":  before,
		"after":   after,
		"changes": AuditModelChanges(AuditModelAttributes(original), AuditModelAttributes(rec)),
	}); err != nil {
		return AccountResult{}, err
	}
	return accountResult(txApp, rec)
}

func createAccount(txApp core.App, tenant *access.AuthorizedTenant, norm normalizedAccount, nowUTC time.Time) (AccountResult, error) {
	parent, err := resolveParentAccount(txApp, tenant.Company.Id, norm.parentID)
	if err != nil {
		return AccountResult{}, err
	}
	if err := validateParentLink(txApp, tenant.Company.Id, "", parent, norm.accountType); err != nil {
		return AccountResult{}, err
	}
	taken, err := accountCodeTaken(txApp, tenant.Company.Id, norm.code, "")
	if err != nil {
		return AccountResult{}, err
	}
	if taken {
		return AccountResult{}, fmt.Errorf("%w: account code %q already exists", ErrAccountConflict, norm.code)
	}

	publicID, err := NextSequence(txApp, SequenceScopePublicAccounts)
	if err != nil {
		return AccountResult{}, err
	}

	col, err := txApp.FindCollectionByNameOrId(CollectionAccounts)
	if err != nil {
		return AccountResult{}, fmt.Errorf("load %s collection: %w", CollectionAccounts, err)
	}
	rec := core.NewRecord(col)
	rec.Set("public_id", publicID)
	rec.Set("company", tenant.Company.Id)
	rec.Set("is_system", false)
	rec.Set("balance_cents", int64(0))
	applyAccountMutation(rec, parent, norm, false)
	if err := txApp.Save(rec); err != nil {
		if isAccountCodeConflict(err) {
			return AccountResult{}, fmt.Errorf("%w: account code %q already exists", ErrAccountConflict, norm.code)
		}
		if isUniqueConstraintError(err) {
			return AccountResult{}, fmt.Errorf("%w: account id insert race: %w", errRetryableTxRace, err)
		}
		return AccountResult{}, fmt.Errorf("create account: %w", err)
	}
	if err := writeAccountAuditRow(txApp, tenant, nowUTC, auditActionAccountCreated, rec.Id, map[string]any{
		"account":    snapshotAccount(txApp, rec),
		"attributes": AuditModelAttributes(rec),
	}); err != nil {
		return AccountResult{}, err
	}
	return accountResult(txApp, rec)
}

func normalizeAccountInput(input AccountInput) (normalizedAccount, error) {
	if input.ID < 0 || input.ID > MaxSafeCents {
		return normalizedAccount{}, fmt.Errorf("%w: account id is out of range", ErrInvalidAccount)
	}
	if input.ParentID < 0 || input.ParentID > MaxSafeCents {
		return normalizedAccount{}, fmt.Errorf("%w: parent id is out of range", ErrInvalidAccount)
	}
	if input.ID == 0 && strings.TrimSpace(input.ExpectedUpdated) != "" {
		return normalizedAccount{}, fmt.Errorf("%w: expected_updated must be empty when creating an account", ErrInvalidAccount)
	}
	if input.DefaultTaxCodeSet && (input.DefaultTaxCodeID < 0 || input.DefaultTaxCodeID > MaxSafeCents) {
		return normalizedAccount{}, ErrInvalidAccountDefaultTaxCode
	}

	code := strings.TrimSpace(input.Code)
	name := strings.TrimSpace(input.Name)
	subtype := strings.TrimSpace(input.Subtype)
	description := strings.TrimSpace(input.Description)
	expected := strings.TrimSpace(input.ExpectedUpdated)

	if code == "" || name == "" || subtype == "" {
		return normalizedAccount{}, fmt.Errorf("%w: code, name, and subtype are required", ErrInvalidAccount)
	}
	if utf8.RuneCountInString(code) > maxAccountCodeRunes {
		return normalizedAccount{}, fmt.Errorf("%w: code exceeds %d characters", ErrInvalidAccount, maxAccountCodeRunes)
	}
	if utf8.RuneCountInString(name) > maxAccountNameRunes {
		return normalizedAccount{}, fmt.Errorf("%w: name exceeds %d characters", ErrInvalidAccount, maxAccountNameRunes)
	}
	if utf8.RuneCountInString(description) > maxLongTextBytes || len(description) > maxLongTextBytes {
		return normalizedAccount{}, fmt.Errorf("%w: description exceeds %d characters", ErrInvalidAccount, maxLongTextBytes)
	}
	if strings.ContainsAny(code, "\r\n\x00") || strings.ContainsAny(name, "\r\n\x00") || strings.ContainsRune(description, '\x00') {
		return normalizedAccount{}, fmt.Errorf("%w: text contains control characters", ErrInvalidAccount)
	}
	if strings.ContainsAny(expected, "\r\n\x00") {
		return normalizedAccount{}, fmt.Errorf("%w: expected_updated contains control characters", ErrInvalidAccount)
	}

	accountType, normal, ok := accountClassForSubtype(subtype)
	if !ok {
		return normalizedAccount{}, fmt.Errorf("%w: unknown account subtype %q", ErrInvalidAccount, subtype)
	}
	return normalizedAccount{
		id:                 input.ID,
		expectedUpdated:    expected,
		code:               code,
		name:               name,
		subtype:            subtype,
		description:        description,
		parentID:           input.ParentID,
		active:             input.Active,
		accountType:        accountType,
		normalBalance:      normal,
		defaultTaxSet:      input.DefaultTaxCodeSet,
		defaultTaxPublicID: input.DefaultTaxCodeID,
	}, nil
}

// accountClassForSubtype mirrors App\Enums\AccountSubtype::type and
// AccountType::normalBalance. Callers cannot choose type or normal side.
func accountClassForSubtype(subtype string) (accountType, normalBalance string, ok bool) {
	switch subtype {
	case "bank", "accounts_receivable", "undeposited_funds", "inventory", "current_asset", "fixed_asset", "other_asset":
		return "asset", normalBalanceDebit, true
	case "accounts_payable", "credit_card", "tax_payable", "current_liability", "long_term_liability", "other_liability":
		return "liability", normalBalanceCredit, true
	case "equity", "retained_earnings", "unrestricted_net_assets", "restricted_net_assets", "endowment_net_assets":
		return "equity", normalBalanceCredit, true
	case "income", "other_income":
		return "income", normalBalanceCredit, true
	case "cost_of_goods_sold", "expense", "other_expense":
		return "expense", normalBalanceDebit, true
	default:
		return "", "", false
	}
}

func findCompanyAccount(txApp core.App, companyID string, publicID int64) (*core.Record, error) {
	rec, err := txApp.FindFirstRecordByFilter(
		CollectionAccounts,
		"company = {:company} && public_id = {:public_id}",
		dbx.Params{"company": companyID, "public_id": publicID},
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("lookup account %d: %w", publicID, err)
	}
	if rec == nil || rec.GetString("company") != companyID || accountDeleted(rec) {
		return nil, nil
	}
	return rec, nil
}

// resolveDefaultTaxCode maps a presented public id to the company tax code
// record. ID 0 clears the relation. An unknown or foreign id fails before any
// account write so the caller can roll the surrounding transaction back.
func resolveDefaultTaxCode(txApp core.App, companyID string, norm *normalizedAccount) error {
	if norm == nil || !norm.defaultTaxSet {
		return nil
	}
	if norm.defaultTaxPublicID == 0 {
		norm.defaultTaxRecordID = ""
		return nil
	}
	rec, err := txApp.FindFirstRecordByFilter(
		CollectionTaxCodes,
		"company = {:company} && public_id = {:public_id}",
		dbx.Params{"company": companyID, "public_id": norm.defaultTaxPublicID},
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalidAccountDefaultTaxCode
		}
		return fmt.Errorf("lookup default tax code %d: %w", norm.defaultTaxPublicID, err)
	}
	if rec == nil || rec.GetString("company") != companyID {
		return ErrInvalidAccountDefaultTaxCode
	}
	norm.defaultTaxRecordID = rec.Id
	return nil
}

func resolveParentAccount(txApp core.App, companyID string, parentPublicID int64) (*core.Record, error) {
	if parentPublicID == 0 {
		return nil, nil
	}
	parent, err := findCompanyAccount(txApp, companyID, parentPublicID)
	if err != nil {
		return nil, err
	}
	if parent == nil {
		return nil, fmt.Errorf("%w: parent account was not found", ErrInvalidAccount)
	}
	return parent, nil
}

func accountDeleted(rec *core.Record) bool {
	if rec == nil {
		return true
	}
	return !rec.GetDateTime("deleted_at").IsZero()
}

func accountTypeLocked(txApp core.App, companyID string, rec *core.Record) (bool, error) {
	if rec.GetBool("is_system") {
		return true, nil
	}
	return accountHasLedgerReference(txApp, companyID, rec.Id)
}

func accountHasLedgerReference(txApp core.App, companyID, accountRecordID string) (bool, error) {
	var exists int
	err := txApp.DB().NewQuery(`
		SELECT 1
		FROM ` + CollectionJournalLines + `
		WHERE company = {:company}
		  AND account = {:account}
		LIMIT 1
	`).Bind(dbx.Params{
		"company": companyID,
		"account": accountRecordID,
	}).Row(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check account journal lines: %w", err)
	}
	return exists > 0, nil
}

func accountInputMatches(rec *core.Record, parent *core.Record, norm normalizedAccount, locked bool) bool {
	if strings.TrimSpace(rec.GetString("code")) != norm.code ||
		strings.TrimSpace(rec.GetString("name")) != norm.name ||
		strings.TrimSpace(rec.GetString("subtype")) != norm.subtype ||
		strings.TrimSpace(rec.GetString("description")) != norm.description ||
		rec.GetBool("is_active") != norm.active {
		return false
	}
	wantParent := ""
	if parent != nil {
		wantParent = parent.Id
	}
	if rec.GetString("parent") != wantParent {
		return false
	}
	if norm.defaultTaxSet && rec.GetString("default_tax_code") != norm.defaultTaxRecordID {
		return false
	}
	if locked {
		return true
	}
	return strings.TrimSpace(rec.GetString("type")) == norm.accountType &&
		strings.TrimSpace(rec.GetString("normal_balance")) == norm.normalBalance
}

func accountUpdatedMatches(rec *core.Record, expected string) bool {
	if expected == "" {
		return false
	}
	current := rec.GetDateTime("updated")
	if current.String() == expected {
		return true
	}
	parsed, err := types.ParseDateTime(expected)
	if err != nil || parsed.IsZero() {
		return false
	}
	return current.Equal(parsed)
}

// PocketBase persists millisecond timestamps. Advance the persisted token even
// when two writes share a millisecond or the system clock moves backwards.
func advanceAccountUpdated(rec *core.Record) {
	previous := rec.GetDateTime("updated")
	next := types.NowDateTime()
	if next.String() <= previous.String() {
		next = previous.Add(time.Millisecond)
	}
	rec.SetRaw("updated", next)
}

func effectiveAccountType(rec *core.Record, norm normalizedAccount, locked bool) string {
	if locked {
		return strings.TrimSpace(rec.GetString("type"))
	}
	return norm.accountType
}

func validateParentLink(txApp core.App, companyID, childRecordID string, parent *core.Record, childType string) error {
	if parent == nil {
		return nil
	}
	if parent.GetString("company") != companyID || accountDeleted(parent) {
		return fmt.Errorf("%w: parent account was not found", ErrInvalidAccount)
	}
	if childRecordID != "" && parent.Id == childRecordID {
		return fmt.Errorf("%w: an account cannot be its own parent", ErrInvalidAccount)
	}
	parentType := strings.TrimSpace(parent.GetString("type"))
	if childType == "" || parentType != childType {
		return fmt.Errorf("%w: the parent account must be the same account type", ErrInvalidAccount)
	}
	if childRecordID == "" {
		return nil
	}
	return ensureParentChain(txApp, companyID, childRecordID, parent)
}

// ensureParentChain rejects a parent whose ancestor chain already includes the
// child. A pre-existing loop that does not include the child stops the walk
// without failing, matching ValidAccountParent.
func ensureParentChain(txApp core.App, companyID, childRecordID string, parent *core.Record) error {
	seen := make(map[string]struct{}, 8)
	current := parent
	for hop := 0; current != nil; hop++ {
		if hop > maxAccountParentHops {
			return fmt.Errorf("%w: parent chain is too deep", ErrInvalidAccount)
		}
		if current.Id == childRecordID {
			return fmt.Errorf("%w: that parent would create a circular relationship", ErrInvalidAccount)
		}
		if _, dup := seen[current.Id]; dup {
			return nil
		}
		seen[current.Id] = struct{}{}
		if current.GetString("company") != companyID || accountDeleted(current) {
			return fmt.Errorf("%w: parent account was not found", ErrInvalidAccount)
		}
		nextID := strings.TrimSpace(current.GetString("parent"))
		if nextID == "" {
			return nil
		}
		if nextID == childRecordID {
			return fmt.Errorf("%w: that parent would create a circular relationship", ErrInvalidAccount)
		}
		next, err := txApp.FindRecordById(CollectionAccounts, nextID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: parent account was not found", ErrInvalidAccount)
			}
			return fmt.Errorf("load parent account: %w", err)
		}
		current = next
	}
	return nil
}

func accountCodeTaken(txApp core.App, companyID, code, excludeRecordID string) (bool, error) {
	var exists int
	query := `
		SELECT 1
		FROM ` + CollectionAccounts + `
		WHERE company = {:company}
		  AND code = {:code}
	`
	params := dbx.Params{
		"company": companyID,
		"code":    code,
	}
	if excludeRecordID != "" {
		query += " AND id != {:exclude_id}"
		params["exclude_id"] = excludeRecordID
	}
	query += " LIMIT 1"
	err := txApp.DB().NewQuery(query).Bind(params).Row(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check account code uniqueness: %w", err)
	}
	return exists > 0, nil
}

// applyAccountMutation writes caller-owned fields only. is_system and
// balance_cents stay as they were loaded (or as create set them) so a save
// cannot clear a system flag or rebuild a balance cache.
func applyAccountMutation(rec *core.Record, parent *core.Record, norm normalizedAccount, locked bool) {
	rec.Set("code", norm.code)
	rec.Set("name", norm.name)
	rec.Set("description", norm.description)
	rec.Set("is_active", norm.active)
	if parent == nil {
		rec.Set("parent", "")
	} else {
		rec.Set("parent", parent.Id)
	}
	if norm.defaultTaxSet {
		rec.Set("default_tax_code", norm.defaultTaxRecordID)
	}
	if locked {
		return
	}
	rec.Set("subtype", norm.subtype)
	rec.Set("type", norm.accountType)
	rec.Set("normal_balance", norm.normalBalance)
}

func isAccountCodeConflict(err error) bool {
	if !isUniqueConstraintError(err) {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "code")
}

func accountResult(txApp core.App, rec *core.Record) (AccountResult, error) {
	publicID, err := int64FromRecord(rec, "public_id")
	if err != nil {
		return AccountResult{}, fmt.Errorf("read account public id: %w", err)
	}
	balance, err := int64FromRecord(rec, "balance_cents")
	if err != nil {
		return AccountResult{}, fmt.Errorf("read account balance_cents: %w", err)
	}
	var parentPublicID int64
	if parentRecordID := strings.TrimSpace(rec.GetString("parent")); parentRecordID != "" {
		parent, err := txApp.FindRecordById(CollectionAccounts, parentRecordID)
		if err != nil {
			return AccountResult{}, fmt.Errorf("load parent account: %w", err)
		}
		parentPublicID, err = int64FromRecord(parent, "public_id")
		if err != nil {
			return AccountResult{}, fmt.Errorf("read parent public id: %w", err)
		}
	}
	return AccountResult{
		ID:            publicID,
		ParentID:      parentPublicID,
		Code:          rec.GetString("code"),
		Name:          rec.GetString("name"),
		Type:          rec.GetString("type"),
		Subtype:       rec.GetString("subtype"),
		NormalBalance: rec.GetString("normal_balance"),
		Description:   rec.GetString("description"),
		Active:        rec.GetBool("is_active"),
		System:        rec.GetBool("is_system"),
		BalanceCents:  balance,
		Updated:       rec.GetDateTime("updated").String(),
	}, nil
}

func snapshotAccount(txApp core.App, rec *core.Record) map[string]any {
	publicID, _ := int64FromRecord(rec, "public_id")
	balance, balanceErr := int64FromRecord(rec, "balance_cents")
	var parentPublicID int64
	if parentRecordID := strings.TrimSpace(rec.GetString("parent")); parentRecordID != "" {
		if parent, err := txApp.FindRecordById(CollectionAccounts, parentRecordID); err == nil && parent != nil {
			parentPublicID, _ = int64FromRecord(parent, "public_id")
		}
	}
	snap := map[string]any{
		"id":             publicID,
		"record_id":      rec.Id,
		"parent_id":      parentPublicID,
		"code":           rec.GetString("code"),
		"name":           rec.GetString("name"),
		"type":           rec.GetString("type"),
		"subtype":        rec.GetString("subtype"),
		"normal_balance": rec.GetString("normal_balance"),
		"description":    rec.GetString("description"),
		"active":         rec.GetBool("is_active"),
		"system":         rec.GetBool("is_system"),
	}
	if rec.Collection() != nil && rec.Collection().Fields.GetByName("default_tax_code") != nil {
		snap["default_tax_code_id"] = accountDefaultTaxPublicID(txApp, rec)
	}
	if balanceErr == nil {
		snap["balance_cents"] = balance
	}
	return snap
}

func accountDefaultTaxPublicID(txApp core.App, rec *core.Record) any {
	recordID := strings.TrimSpace(rec.GetString("default_tax_code"))
	if recordID == "" {
		return nil
	}
	tax, err := txApp.FindRecordById(CollectionTaxCodes, recordID)
	if err != nil || tax == nil {
		return nil
	}
	publicID, err := int64FromRecord(tax, "public_id")
	if err != nil {
		return nil
	}
	return publicID
}

// writeAccountAuditRow appends one account save to the company audit chain.
// The call shape stays local so SaveAccount does not depend on journal audit
// rows. The body delegates to audit.Append, which owns sequence and hash links.
func writeAccountAuditRow(
	txApp core.App,
	tenant *access.AuthorizedTenant,
	nowUTC time.Time,
	action, resourceID string,
	payload map[string]any,
) error {
	if tenant == nil || tenant.Company == nil || tenant.Principal == nil {
		return fmt.Errorf("write account audit row: missing tenant")
	}
	actorCollection := strings.TrimSpace(tenant.Principal.Collection)
	if actorCollection == "" {
		actorCollection = string(tenant.Principal.Kind)
	}
	if payload == nil {
		payload = map[string]any{}
	}
	if err := audit.Append(txApp, audit.Event{
		RequestDetails:  tenant.Principal.AuditRequest,
		CompanyID:       tenant.Company.Id,
		ActorCollection: actorCollection,
		ActorID:         tenant.Principal.ActorID,
		Action:          action,
		ResourceType:    auditResourceAccount,
		ResourceID:      resourceID,
		OccurredAt:      nowUTC,
		Payload:         boundAuditPayload(payload),
	}); err != nil {
		return fmt.Errorf("save audit row %q: %w", action, err)
	}
	return nil
}
