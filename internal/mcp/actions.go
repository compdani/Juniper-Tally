package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/audit"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/companies"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/oauth"
)

const proposalsCollection = "mcp_write_proposals"

type authenticateKey struct{}
type authenticateFunc func(core.App) (*access.AuthorizedTenant, string, []string, error)
type actionError struct{ message string }

func (e *actionError) Error() string { return e.message }

var errProposalMissing = &actionError{"No proposal was found for that token and credential in this organization. Propose the write again to get a fresh token."}

type action struct {
	kind, name, title, ability string
	section                    auth.Section
	fields                     []field
}

var actions = []action{
	{"invoice", "propose-invoice", "Propose Invoice", "invoices:write", auth.SectionCustomers, []field{
		{"customer", "string", "Customer name."}, {"contact_id", "integer", "Customer API ID."},
		{"invoice_date", "string", "Invoice date (YYYY-MM-DD)."}, {"due_date", "string", "Optional due date."},
		{"customer_message", "string", "Optional customer message."},
		{"lines", "array", "Invoice lines with account or account_id, description, quantity, unit_price or unit_price_cents, and optional tax_code_id."},
	}},
	{"bill", "propose-bill", "Propose Bill", "bills:write", auth.SectionVendors, []field{
		{"vendor", "string", "Vendor name."}, {"contact_id", "integer", "Vendor API ID."},
		{"bill_date", "string", "Bill date (YYYY-MM-DD)."}, {"due_date", "string", "Optional due date."},
		{"vendor_reference", "string", "Optional vendor reference."},
		{"lines", "array", "Bill lines with account or account_id, description, quantity, unit_price or unit_price_cents, and optional tax_code_id."},
	}},
	{"expense", "propose-expense", "Propose Expense", "journal-entries:write", auth.SectionAccounting, []field{
		{"date", "string", "Expense date (YYYY-MM-DD)."}, {"expense_account", "string", "Expense account name or code."},
		{"expense_account_id", "integer", "Expense account API ID."}, {"paid_from", "string", "Payment account name or code."},
		{"paid_from_account_id", "integer", "Payment account API ID."}, {"amount", "number", "Amount in dollars."},
		{"amount_cents", "integer", "Amount in cents."},
	}},
	{"deposit", "propose-deposit", "Propose Deposit", "deposits:write", auth.SectionBanking, bankFields("deposit")},
	{"check", "propose-check", "Propose Check", "cheques:write", auth.SectionBanking, append(bankFields("check"), checkFields...)},
	{"transfer", "propose-transfer", "Propose Transfer", "transfers:write", auth.SectionBanking, bankFields("transfer")},
	{"card_payment", "propose-card-payment", "Propose Card Payment", "transfers:write", auth.SectionBanking, bankFields("card_payment")},
	{"edit_memo", "propose-edit-memo", "Propose Memo Edits", "deposits:write|cheques:write|transfers:write|journal-entries:write", auth.SectionBanking, []field{
		{"entry_no", "string", "Exact journal number of a posted deposit, check, transfer or manual journal. For batches supply entry_no on each line instead."},
		{"deposit_id", "integer", "Deposit API ID instead of entry_no."},
		{"check_id", "integer", "Check API ID instead of entry_no."},
		{"transfer_id", "integer", "Transfer API ID instead of entry_no."},
		{"entry_id", "integer", "Manual journal API ID instead of entry_no."},
		{"memo", "string", "Shared transfer memo or manual journal header. Use instead of lines."},
		{"lines", "array", "Each edit requires memo and an exact account name/code, account_id, or 1-based line_number. Deposit and check numbering excludes the bank line. Omit the line selector to edit a shared transfer memo or manual journal header. Up to 200 edits."},
	}},
	{"set_class", "propose-set-class", "Propose Class Change", "deposits:write|cheques:write", auth.SectionBanking, []field{
		{"entry_no", "string", "Exact journal number of a posted deposit or check. For batches supply entry_no on each line instead."},
		{"deposit_id", "integer", "Deposit API ID instead of entry_no."},
		{"check_id", "integer", "Check API ID instead of entry_no."},
		{"class", "string", "New class by exact existing name. Applies to every selected line that has no class of its own."},
		{"class_id", "integer", "Class API ID instead of class."},
		{"clear_class", "boolean", "Set to true to remove the class instead."},
		{"lines", "array", "Optional. Omit to change every direct account line of one transaction. Select a line by exact account name/code, account_id, or 1-based line_number, which excludes the bank line. For batches give entry_no on each row, with no line selector to change the whole transaction. Up to 200 rows."},
	}},
	{"renumber_check", "propose-renumber-check", "Propose Check Renumbering", "cheques:write", auth.SectionBanking, append(slices.Clone(checkSelectors), field{"new_check_number", "string", "Replacement check number, including any prefix such as DR-. Only the check number changes."})},
	{"void_check", "propose-void-check", "Propose Check Void", "cheques:write", auth.SectionBanking, checkSelectors},
	{"delete_journal", "propose-delete-journal-entry", "Propose Journal Entry Deletion", "journal-entries:write", auth.SectionAccounting, journalFields},
	{"convert_journal", "propose-convert-journal-entry", "Propose Journal Entry Conversion", "journal-entries:write", auth.SectionAccounting, slices.Concat(journalFields, []field{
		{"target_type", "string", "Convert a manual journal (splits supported except for transfers) to deposit, check, transfer or card_payment, preserving date, amount, accounts and posting status."},
	}, checkFields)},
	{"journal_entry", "propose-journal-entry", "Propose Journal Entry", "journal-entries:write", auth.SectionAccounting, []field{
		{"entry_date", "string", "Journal entry date (YYYY-MM-DD)."},
		{"lines", "array", "Balanced journal lines with account or account_id, debit or debit_cents, credit or credit_cents, and optional memo."},
	}},
}

type proposalPayload struct {
	MemoEdits       []memoEdit                  `json:"memo_edits,omitempty"`
	Check           *checkChange                `json:"check,omitempty"`
	Bank            *bankProposal               `json:"bank,omitempty"`
	Source          *journalSource              `json:"source,omitempty"`
	Kind            string                      `json:"kind"`
	Date            string                      `json:"date"`
	Memo            string                      `json:"memo,omitempty"`
	Post            bool                        `json:"post"`
	ContactID       int64                       `json:"contact_id,omitempty"`
	DueDate         string                      `json:"due_date,omitempty"`
	VendorReference string                      `json:"vendor_reference,omitempty"`
	CustomerMessage string                      `json:"customer_message,omitempty"`
	Document        []ledger.DocumentLineInput  `json:"document,omitempty"`
	Journal         []ledger.V1JournalLineInput `json:"journal,omitempty"`
}

func actionServer(policy *access.Access) server {
	s := server{
		name: "LineLedger Business Actions", policy: policy,
		instructions: "Show the proposal preview to the user and wait for explicit approval before confirming a change. Amounts are in dollars unless a cents field is specified.",
	}
	for _, spec := range actions {
		fields := spec.fields
		if !inPlaceEdit(spec.kind) && !isCheckChange(spec.kind) && spec.kind != "delete_journal" && spec.kind != "convert_journal" {
			fields = append(slices.Clone(fields), field{"memo", "string", "An optional memo."}, field{"post", "boolean", "Post on confirmation. Defaults to true."})
		}
		description := "Validate a proposed write and return a preview and confirmation token."
		switch spec.kind {
		case "edit_memo":
			description += " Edit posted deposit, check, transfer or manual journal memos in place. Source descriptions and linked journal lines stay in sync without reposting."
		case "set_class":
			description += " Set, change or remove the class on existing posted deposits and checks in place, without reposting. New transactions take a class in their own propose tool."
		case "renumber_check":
			description += " Change an existing check number without voiding its linked journal."
		case "void_check":
			description += " Reverse a posted check on the company’s current date. For number corrections use propose-renumber-check-tool."
		}
		if split := splitDescriptions[spec.kind]; split != "" {
			description += " " + split
		}
		entry := readTool(spec.name, spec.title, description, spec.ability,
			s.propose(spec), fields...)
		entry.sections = []auth.Section{spec.section}
		if spec.kind == "edit_memo" {
			entry.sections = append(entry.sections, auth.SectionAccounting)
		}
		entry.scope = oauth.WriteScope
		entry.isWrite = true
		entry.Annotations = &toolAnnotations{
			ReadOnlyHint:    false,
			DestructiveHint: false,
			IdempotentHint:  false,
			OpenWorldHint:   false,
		}
		addWriteLineSchema(entry, spec)
		s.tools = append(s.tools, entry)
	}
	confirm := readTool("confirm-proposal", "Confirm Proposal", "Commit a proposal using its confirmation token after the user approves the preview.", "", s.confirm,
		field{"token", "string", "The token returned by the propose tool."})
	confirm.abilities = nil
	confirm.scope = oauth.WriteScope
	confirm.isWrite = true
	confirm.Annotations = &toolAnnotations{
		ReadOnlyHint:    false,
		DestructiveHint: true,
		IdempotentHint:  true,
		OpenWorldHint:   false,
	}
	s.tools = append(s.tools, confirm)
	return s
}

func addWriteLineSchema(entry tool, spec action) {
	if !inPlaceEdit(spec.kind) && splitDescriptions[spec.kind] == "" && spec.kind != "invoice" && spec.kind != "bill" && spec.kind != "journal_entry" {
		return
	}
	p := entry.InputSchema.(map[string]any)["properties"].(map[string]any)
	properties := map[string]any{
		"account":    map[string]string{"type": "string"},
		"account_id": map[string]string{"type": "integer"},
	}
	if spec.kind == "edit_memo" {
		properties["entry_no"] = map[string]string{"type": "string"}
		properties["line_number"] = map[string]string{"type": "integer"}
		properties["memo"] = map[string]string{"type": "string"}
	} else if spec.kind == "set_class" {
		properties["entry_no"] = map[string]string{"type": "string"}
		properties["line_number"] = map[string]string{"type": "integer"}
		properties["class"] = map[string]string{"type": "string"}
		properties["class_id"] = map[string]string{"type": "integer"}
		properties["clear_class"] = map[string]string{"type": "boolean"}
	} else if splitDescriptions[spec.kind] != "" {
		properties["description"] = map[string]string{"type": "string"}
		properties["amount"] = map[string]string{"type": "number"}
		properties["amount_cents"] = map[string]string{"type": "integer"}
		if takesClass(spec.kind) {
			properties["class"] = map[string]string{"type": "string"}
			properties["class_id"] = map[string]string{"type": "integer"}
		}
	} else if spec.kind == "journal_entry" {
		properties["memo"] = map[string]string{"type": "string"}
		for _, key := range []string{"debit", "credit"} {
			properties[key] = map[string]string{"type": "number"}
			properties[key+"_cents"] = map[string]string{"type": "integer"}
		}
	} else {
		properties["description"] = map[string]string{"type": "string"}
		properties["quantity"] = map[string]string{"type": "number"}
		properties["unit_price"] = map[string]string{"type": "number"}
		properties["unit_price_cents"] = map[string]string{"type": "integer"}
		properties["tax_code_id"] = map[string]string{"type": "integer"}
	}
	old := p["lines"].(map[string]string)
	p["lines"] = map[string]any{
		"type": "array", "description": old["description"],
		"items": map[string]any{"type": "object", "properties": properties},
	}
}

func (s server) propose(spec action) toolHandler {
	return func(ctx context.Context, app core.App, _ *access.AuthorizedTenant, args arguments) (string, error) {
		var out string
		err := app.RunInTransaction(func(tx core.App) error {
			tenant, credential, err := s.writeTenant(ctx, tx)
			if err != nil {
				return err
			}
			if !inPlaceEdit(spec.kind) && !s.allowed(tx, tenant, []string{spec.ability}, []auth.Section{spec.section}) {
				return &actionError{"This credential does not have permission to propose this write."}
			}
			if spec.kind == "convert_journal" && !s.canBank(tx, tenant, args.text("target_type")) {
				return &actionError{"Choose a permitted banking target: deposit, check, transfer or card_payment."}
			}
			payload, err := s.prepareProposal(tx, tenant, spec.kind, args)
			if err != nil {
				return err
			}
			preview, err := s.previewProposal(tx, tenant, spec, payload)
			if err != nil {
				return err
			}
			displayPreview := preview
			if lock := tenant.Company.GetString("lock_date"); lock != "" && payload.Date <= lock {
				displayPreview += fmt.Sprintf("\nWARNING: %s is on or before the books lock date (%s). Confirming will be rejected.", payload.Date, lock)
			}
			canonical, err := json.Marshal(payload)
			if err != nil {
				return err
			}
			token := base64.RawURLEncoding.EncodeToString(randBytes())
			col, err := tx.FindCollectionByNameOrId(proposalsCollection)
			if err != nil {
				return err
			}
			now := time.Now().UTC()
			expiry := now.Add(24 * time.Hour)
			rec := core.NewRecord(col)
			rec.Set("company", tenant.Company.Id)
			rec.Set("actor", actorBinding(tenant))
			rec.Set("credential", credential)
			rec.Set("token_hash", digest(token))
			rec.Set("payload", string(canonical))
			rec.Set("payload_hash", digest(string(canonical)))
			rec.Set("preview", preview)
			rec.Set("expires_at", expiry)
			if err := tx.Save(rec); err != nil {
				return err
			}
			if err := auditProposal(tx, tenant, rec.Id, "mcp.proposal_created", payload.Kind, now); err != nil {
				return err
			}
			out = displayPreview + "\n\nNothing has been written yet. This is a proposal only.\nTo commit it, call the confirm-proposal tool with token: " + token + "\nThe proposal expires at " + expiry.Format(time.RFC3339) + "."
			return nil
		})
		return out, err
	}
}

func randBytes() []byte {
	var value [32]byte
	_, _ = rand.Read(value[:])
	return value[:]
}

func (s server) authenticatedTenant(ctx context.Context, app core.App) (*access.AuthorizedTenant, string, []string, error) {
	authenticate, ok := ctx.Value(authenticateKey{}).(authenticateFunc)
	if !ok {
		return nil, "", nil, access.ErrUnauthenticated
	}
	tenant, credential, scopes, err := authenticate(app)
	if err != nil || credential == "" {
		return nil, "", nil, access.ErrUnauthenticated
	}
	return tenant, credential, scopes, nil
}

func (s server) writeTenant(ctx context.Context, app core.App) (*access.AuthorizedTenant, string, error) {
	tenant, credential, scopes, err := s.authenticatedTenant(ctx, app)
	if err != nil {
		return nil, "", err
	}
	if !s.hasOAuthScope(tenant, scopes, oauth.WriteScope) {
		return nil, "", &actionError{"This credential does not have permission to propose this write."}
	}
	if !companies.MCPWritesOperatorEnabled() {
		return nil, "", &actionError{"Agentic writes are disabled on this server. An operator must enable them (MCP_WRITE_ENABLED)."}
	}
	if !companies.CompanyMCPWritesEnabled(tenant.Company) {
		return nil, "", &actionError{"This organization has not enabled agentic writes. Turn them on in the LineLedger settings first."}
	}
	return tenant, credential, nil
}

func actorBinding(tenant *access.AuthorizedTenant) string {
	return string(tenant.Principal.Kind) + ":" + tenant.Principal.ActorID
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func auditProposal(tx core.App, tenant *access.AuthorizedTenant, id, event, kind string, now time.Time) error {
	collection := tenant.Principal.Collection
	if tenant.Principal.Kind == access.ActorAPIKey {
		collection = "company_api_keys"
	}
	return audit.Append(tx, audit.Event{
		RequestDetails: tenant.Principal.AuditRequest,
		CompanyID:      tenant.Company.Id, ActorCollection: collection, ActorID: tenant.Principal.ActorID,
		Action: event, ResourceType: "mcp_write_proposal", ResourceID: id, OccurredAt: now,
		Payload: map[string]any{"tool": kind},
	})
}

func (s server) confirm(ctx context.Context, app core.App, _ *access.AuthorizedTenant, args arguments) (string, error) {
	var out string
	err := app.RunInTransaction(func(tx core.App) error {
		tenant, credential, scopes, err := s.authenticatedTenant(ctx, tx)
		if err != nil {
			return err
		}
		token := args.text("token")
		if raw, err := base64.RawURLEncoding.Strict().DecodeString(token); err != nil || len(raw) != 32 {
			return errProposalMissing
		}
		rec, err := tx.FindFirstRecordByFilter(proposalsCollection,
			"company = {:company} && token_hash = {:hash} && actor = {:actor} && credential = {:credential}",
			dbx.Params{"company": tenant.Company.Id, "hash": digest(token), "actor": actorBinding(tenant), "credential": credential})
		if err != nil {
			return errProposalMissing
		}
		canonical := rec.GetString("payload")
		if subtle.ConstantTimeCompare([]byte(digest(canonical)), []byte(rec.GetString("payload_hash"))) != 1 {
			return errProposalMissing
		}
		// Repeating a confirmed token is always a clean no-op, before expiry,
		// opt-in and ability checks, exactly like Laravel's ConfirmProposalTool.
		if result := rec.GetString("result"); result != "" {
			out = result
			return nil
		}
		var payload proposalPayload
		if json.Unmarshal([]byte(canonical), &payload) != nil {
			return errProposalMissing
		}
		index := slices.IndexFunc(actions, func(a action) bool { return a.kind == payload.Kind })
		if index < 0 {
			return errProposalMissing
		}
		spec := actions[index]
		if !companies.MCPWritesOperatorEnabled() {
			return &actionError{"Agentic writes are disabled on this server. An operator must enable them (MCP_WRITE_ENABLED)."}
		}
		if !companies.CompanyMCPWritesEnabled(tenant.Company) {
			return &actionError{"This organization has not enabled agentic writes. Turn them on in the LineLedger settings first."}
		}
		if !s.hasOAuthScope(tenant, scopes, oauth.WriteScope) || !inPlaceEdit(spec.kind) && !s.allowed(tx, tenant, []string{spec.ability}, []auth.Section{spec.section}) {
			return &actionError{"This credential does not have permission to confirm this write."}
		}
		if payload.Kind == "convert_journal" && (payload.Bank == nil || !s.canBank(tx, tenant, payload.Bank.Type)) {
			return &actionError{"This credential cannot create the replacement transaction."}
		}
		now := time.Now().UTC()
		if !rec.GetDateTime("expires_at").Time().After(now) {
			return &actionError{"This proposal has expired. Propose the write again to get a fresh token."}
		}
		preview, err := s.previewProposal(tx, tenant, spec, payload)
		if err != nil {
			return err
		}
		// A change to any referenced account, contact, tax rate or amounts that
		// changes the preview requires fresh approval.
		if preview != rec.GetString("preview") {
			return &actionError{"The books changed since this proposal was created. Propose the write again to review it."}
		}
		accounts, taxes := payload.references()
		if err := ledger.CheckMCPWriteLocks(tx, tenant, payload.Date, accounts, taxes); err != nil {
			return actionLedgerError(err)
		}
		result, err := commitProposal(ctx, tx, s.policy, tenant, payload)
		if err != nil {
			return actionLedgerError(err)
		}
		out = "Confirmed.\n\n" + rec.GetString("preview") + "\n\n" + result
		rec.Set("result", out)
		rec.Set("confirmed_at", now)
		if err := tx.Save(rec); err != nil {
			return err
		}
		return auditProposal(tx, tenant, rec.Id, "mcp.proposal_confirmed", payload.Kind, now)
	})
	return out, err
}

func actionLedgerError(err error) error {
	switch {
	case errors.Is(err, ledger.ErrPeriodLocked):
		return &actionError{"The books are locked for that date. Nothing was written."}
	case errors.Is(err, ledger.ErrTaxPeriodFiled):
		return &actionError{"A filed sales-tax return locks that date. Nothing was written."}
	case errors.Is(err, ledger.ErrUnbalanced):
		return &actionError{"The entry did not balance. Nothing was written."}
	case errors.Is(err, ledger.ErrMissingExchangeRate):
		return &actionError{"No exchange rate is available for the document date. Nothing was written."}
	default:
		return &actionError{"The proposal could not be validated or committed. Nothing was written."}
	}
}
