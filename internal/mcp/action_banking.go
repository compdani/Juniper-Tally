package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/editlock"
	"github.com/compdani/lineledger/internal/ledger"
)

var checkFields = []field{{"payee", "string", "Payee name, required for checks."}, {"check_number", "string", "Check number, required for checks (up to 40 characters)."}}
var journalFields = []field{{"entry_id", "integer", "Manual journal API ID. Drafts are deleted, posted entries are voided on the original date."}, {"entry_no", "string", "Exact journal entry number instead of entry_id."}}

var bankSides = map[string][2]string{
	"deposit":      {"bank_account", "source_account"},
	"check":        {"expense_account", "bank_account"},
	"transfer":     {"to_account", "from_account"},
	"card_payment": {"card_account", "bank_account"},
}

func bankFields(kind string) []field {
	fields := []field{{"date", "string", "Transaction date (YYYY-MM-DD)."}, {"amount", "number", "Positive amount in home currency."}, {"amount_cents", "integer", "Positive amount in cents instead of amount."}}
	for i, key := range bankSides[kind] {
		side := []string{"Debit", "Credit"}[i]
		fields = append(fields, field{key, "string", side + " account by exact existing name or code. Use the separate ID field for API IDs."}, field{key + "_id", "integer", side + " account API ID."})
	}
	if desc := splitDescriptions[kind]; desc != "" {
		class := ""
		if takesClass(kind) {
			class = " A line can also take an exact class name or class_id."
			fields = append(fields,
				field{"class", "string", "Optional class by exact existing name, for reporting. With lines, applies to every line that has no class of its own."},
				field{"class_id", "integer", "Class API ID instead of class."})
		}
		fields = append(fields, field{"lines", "array", desc + " Each line takes an exact account name/code or account_id, amount or amount_cents and optional description." + class + " Use with bank_account instead of the single offset account."})
	}
	return fields
}

var splitDescriptions = map[string]string{
	"deposit":      "Split deposit: positive amounts credit revenue or other sources, negative amounts debit fees. The bank receives the net total.",
	"check":        "Split check: positive amounts debit accounts, negative amounts credit accounts. The bank pays the positive net total, including for mixed debit and credit lines.",
	"card_payment": "Split card payment: each positive line pays a credit card from the same bank, as one transfer per line.",
}

type bankLine struct {
	AccountID   int64
	Amount      ledger.Cents
	Description string
	ClassID     int64 `json:",omitempty"`
}

type bankProposal struct {
	Lines              []bankLine `json:"lines,omitempty"`
	Type               string
	Debit, Credit      int64
	Amount             ledger.Cents
	Payee, CheckNumber string
	// ClassID tags the offset line of a single-account proposal.
	ClassID int64 `json:",omitempty"`
}

type journalSource struct {
	ID, Revision int64
	RecordID     string
}

func isBanking(kind string) bool { _, ok := bankSides[kind]; return ok }

// Transfers and card payments move money between balance sheet accounts and
// have no lines to classify.
func takesClass(kind string) bool { return kind == "deposit" || kind == "check" || kind == "cheque" }

func (s server) canBank(app core.App, t *access.AuthorizedTenant, kind string) bool {
	for _, spec := range actions {
		if spec.kind == kind && isBanking(kind) {
			return s.allowed(app, t, []string{spec.ability}, []auth.Section{spec.section})
		}
	}
	return false
}

func resolveBankAccount(app core.App, t *access.AuthorizedTenant, args arguments, key string) (*core.Record, error) {
	return resolveExact(app, t, args, key, "accounts", "code = {:value} || name = {:value}")
}

// resolveBankClass returns 0 when the class is left out.
func resolveBankClass(app core.App, t *access.AuthorizedTenant, kind string, args arguments) (int64, error) {
	input := arguments{}
	for _, key := range []string{"class", "class_id"} {
		if raw := args[key]; len(raw) > 0 && string(raw) != "null" && string(raw) != `""` {
			input[key] = raw
		}
	}
	if len(input) == 0 {
		return 0, nil
	}
	if !takesClass(kind) {
		return 0, &actionError{"Only deposits and checks take a class."}
	}
	class, err := resolveExact(app, t, input, "class", ledger.CollectionClassifications, "name = {:value}")
	if err != nil {
		return 0, &actionError{"No matching class was found. Use an exact name in class or a numeric API ID in class_id, not both. classes-tool lists them."}
	}
	return publicID(class), nil
}

// Keep numeric account codes separate from API IDs. A partial name or an
// ambiguous reference must never select a record for a banking write.
func resolveExact(app core.App, t *access.AuthorizedTenant, args arguments, key, collection, filter string) (*core.Record, error) {
	if _, supplied := args[key+"_id"]; supplied {
		id := args.number(key+"_id", 0)
		if id <= 0 || len(args[key]) != 0 {
			return nil, errInvalidArguments
		}
		return resolveByID(app, t, collection, int64(id))
	}
	value := args.text(key)
	if value == "" {
		return nil, errInvalidArguments
	}
	rows, err := records(app, t, collection, filter, "", 2, dbx.Params{"value": value})
	if err != nil || len(rows) != 1 {
		return nil, errInvalidArguments
	}
	return rows[0], nil
}

func (b *bankProposal) addLine(line bankLine) error {
	if line.Amount == 0 || (line.Amount < 0 && b.Type != "deposit" && b.Type != "check") || utf8.RuneCountInString(line.Description) > 4000 || strings.ContainsRune(line.Description, 0) {
		return &actionError{"Provide a nonzero amount and valid description. Only check and deposit lines may be negative."}
	}
	total, err := b.Amount.Add(line.Amount)
	if err != nil {
		return errInvalidArguments
	}
	b.Amount = total
	b.Lines = append(b.Lines, line)
	return nil
}

func (b *bankProposal) bankID() int64 {
	if b.Type == "deposit" {
		return b.Debit
	}
	return b.Credit
}

// Single-account proposals issued before split support remain confirmable.
func (b *bankProposal) offsets(memo string) []bankLine {
	if len(b.Lines) > 0 {
		return b.Lines
	}
	id := b.Debit
	if b.Type == "deposit" {
		id = b.Credit
	}
	return []bankLine{{AccountID: id, Amount: b.Amount, Description: memo, ClassID: b.ClassID}}
}

func prepareSplit(app core.App, t *access.AuthorizedTenant, p proposalPayload, args arguments) (proposalPayload, error) {
	var rows []arguments
	if splitDescriptions[p.Kind] == "" || json.Unmarshal(args["lines"], &rows) != nil || len(rows) == 0 || len(rows) > 200 {
		return p, &actionError{"Provide 1 to 200 split lines for a deposit, check or card payment."}
	}
	for _, key := range bankSides[p.Kind] {
		if key != "bank_account" && (len(args[key]) != 0 || len(args[key+"_id"]) != 0) {
			return p, &actionError{"Use either lines or a single offset account."}
		}
	}
	bank, err := resolveBankAccount(app, t, args, "bank_account")
	if err != nil {
		return p, &actionError{"Provide one existing bank account."}
	}
	shared, err := resolveBankClass(app, t, p.Kind, args)
	if err != nil {
		return p, err
	}
	b := &bankProposal{Type: p.Kind, Payee: args.text("payee"), CheckNumber: args.text("check_number")}
	if p.Kind == "deposit" {
		b.Debit = publicID(bank)
	} else {
		b.Credit = publicID(bank)
	}
	for i, row := range rows {
		a, err := resolveBankAccount(app, t, row, "account")
		if err != nil {
			return p, &actionError{fmt.Sprintf("Line %d: provide one existing account by exact name, code or account_id.", i+1)}
		}
		amount, err := inputCents(row, "amount", false)
		if err != nil || len(row["amount"]) > 0 && len(row["amount_cents"]) > 0 {
			return p, errInvalidArguments
		}
		class, err := resolveBankClass(app, t, p.Kind, row)
		if err != nil {
			return p, &actionError{fmt.Sprintf("Line %d: %s", i+1, err)}
		}
		if class == 0 {
			class = shared
		}
		if err := b.addLine(bankLine{AccountID: publicID(a), Amount: amount, Description: row.text("description"), ClassID: class}); err != nil {
			return p, err
		}
	}
	if len(args["amount"])+len(args["amount_cents"]) > 0 {
		total, err := inputCents(args, "amount", false)
		if err != nil || total != b.Amount || len(args["amount"]) > 0 && len(args["amount_cents"]) > 0 {
			return p, &actionError{"The amount must equal the net sum of all lines."}
		}
	}
	p.Bank = b
	return p, nil
}

func prepareBank(app core.App, t *access.AuthorizedTenant, p proposalPayload, args arguments) (proposalPayload, error) {
	if _, ok := args["lines"]; ok {
		return prepareSplit(app, t, p, args)
	}
	sides := bankSides[p.Kind]
	var ids [2]int64
	for i, key := range sides {
		a, err := resolveBankAccount(app, t, args, key)
		if err != nil {
			return p, &actionError{"Provide one existing account using an exact name or code in " + key + " or a numeric API ID in " + key + "_id."}
		}
		ids[i] = publicID(a)
	}
	amount, err := inputCents(args, "amount", false)
	if err != nil {
		return p, errInvalidArguments
	}
	class, err := resolveBankClass(app, t, p.Kind, args)
	if err != nil {
		return p, err
	}
	p.Bank = &bankProposal{Type: p.Kind, Debit: ids[0], Credit: ids[1], Amount: amount, Payee: args.text("payee"), CheckNumber: args.text("check_number"), ClassID: class}
	return p, nil
}

func prepareJournalChange(app core.App, t *access.AuthorizedTenant, p proposalPayload, args arguments) (proposalPayload, error) {
	id := int64(args.number("entry_id", 0))
	if no := args.text("entry_no"); no != "" {
		if len(args["entry_id"]) != 0 {
			return p, errInvalidArguments
		}
		entries, err := records(app, t, "journal_entries", "entry_no = {:no}", "", 2, dbx.Params{"no": no})
		if err != nil || len(entries) != 1 {
			return p, &actionError{"No unique matching journal entry was found."}
		}
		id = publicID(entries[0])
	}
	if id <= 0 {
		return p, &actionError{"Supply entry_id or entry_no."}
	}
	entry, rows, err := ledger.MCPManualJournal(app, t, id)
	var linked *ledger.V1SourceLinkedError
	if errors.As(err, &linked) {
		switch linked.SourceKind {
		case "deposit":
			return p, &actionError{"This journal belongs to a deposit. To change its line descriptions use propose-edit-memo-tool with entry_no. The linked journal cannot be deleted or converted directly."}
		case "cheque":
			return p, &actionError{"This journal belongs to a check. Use propose-edit-memo-tool for descriptions, propose-renumber-check-tool for its number or propose-void-check-tool to reverse it."}
		case "transfer":
			return p, &actionError{"This journal belongs to a transfer. Use propose-edit-memo-tool for its memo. Make other changes on the transfer."}
		default:
			return p, &actionError{linked.Error()}
		}
	}
	if err != nil {
		return p, memoLockError(err, unavailableJournal)
	}
	p.Source = &journalSource{ID: id, Revision: entry.GetInt64("revision"), RecordID: entry.Id}
	p.Date = entry.GetString("entry_date")
	p.Post = entry.GetBool("is_posted")
	p.Memo = entry.GetString("memo")
	if p.Kind == "convert_journal" {
		if len(rows) < 2 || len(rows) > 201 || (args.text("target_type") == "transfer" && len(rows) != 2) {
			return p, &actionError{"Use 2 to 201 journal lines. Transfers require exactly two."}
		}
		b := &bankProposal{Type: args.text("target_type"), Payee: args.text("payee"), CheckNumber: args.text("check_number")}
		var bankAmount ledger.Cents
		for _, row := range rows {
			for _, key := range []string{"contact", "tax_code", "currency_code", "class", "location", "fund"} {
				if row.GetString(key) != "" {
					return p, &actionError{"Cannot convert a journal with contacts, taxes, foreign currency or dimensions."}
				}
			}
			a, err := app.FindRecordById("accounts", row.GetString("account"))
			if err != nil || a.GetString("company") != t.Company.Id {
				return p, unavailableJournal
			}
			debit, credit := row.GetInt64("debit_cents"), row.GetInt64("credit_cents")
			if !(debit > 0 && credit == 0 || credit > 0 && debit == 0) {
				return p, errInvalidArguments
			}
			if b.Type == "transfer" {
				if debit > 0 {
					b.Debit = publicID(a)
					b.Amount = ledger.Cents(debit)
				} else {
					b.Credit = publicID(a)
					bankAmount = ledger.Cents(credit)
				}
				continue
			}
			if a.GetString("subtype") == "bank" && (b.Type == "deposit" && debit > 0 || b.Type != "deposit" && credit > 0) {
				if bankAmount != 0 {
					return p, &actionError{"Conversion needs a single bank line."}
				}
				bankAmount = ledger.Cents(debit + credit)
				if b.Type == "deposit" {
					b.Debit = publicID(a)
				} else {
					b.Credit = publicID(a)
				}
				continue
			}
			amount := ledger.Cents(debit - credit)
			if b.Type == "deposit" {
				amount = -amount
			}
			if err := b.addLine(bankLine{AccountID: publicID(a), Amount: amount, Description: row.GetString("memo")}); err != nil {
				return p, err
			}
		}
		if bankAmount <= 0 || bankAmount != b.Amount {
			return p, &actionError{"The journal must balance against one bank line."}
		}
		p.Bank = b
	}
	return p, nil
}

var unavailableJournal = &actionError{"The journal is unavailable, reversed or has changed."}

func previewChange(app core.App, t *access.AuthorizedTenant, p proposalPayload, out []string) (string, error) {
	c := t.Company
	if warn := c.GetString("warn_date"); warn != "" && p.Date <= warn {
		out = append(out, "WARNING: This date is on or before the accounting warning date ("+warn+").")
	}
	if src := p.Source; src != nil {
		entry, rows, err := ledger.MCPManualJournal(app, t, src.ID)
		if err != nil || entry.Id != src.RecordID || entry.GetInt64("revision") != src.Revision || entry.GetBool("is_posted") != p.Post || entry.GetString("entry_date") != p.Date || entry.GetString("memo") != p.Memo {
			return "", memoLockError(err, unavailableJournal)
		}
		effect := "Permanently delete draft"
		if p.Post {
			effect = "Void posted journal with a reversal dated " + p.Date
		}
		out = append(out, fmt.Sprintf("%s: %s (ID %d, revision %d)", effect, entry.GetString("entry_no"), src.ID, src.Revision))
		for _, row := range rows {
			a, err := app.FindRecordById("accounts", row.GetString("account"))
			if err != nil || a.GetString("company") != c.Id {
				return "", unavailableJournal
			}
			out = append(out, fmt.Sprintf("Original: %s — debit %s, credit %s %s", accountLabel(a), money(c, ledger.Cents(row.GetInt64("debit_cents"))), money(c, ledger.Cents(row.GetInt64("credit_cents"))), row.GetString("memo")))
		}
		if p.Bank == nil {
			return lines(out)
		}
		out = append(out, "Replace with "+strings.ReplaceAll(p.Bank.Type, "_", " ")+".")
	}
	b := p.Bank
	if b.Amount <= 0 || b.Debit == b.Credit || !isBanking(b.Type) {
		return "", &actionError{"A positive amount and two distinct accounts are required."}
	}
	type posting struct {
		id          int64
		side        int
		amount      ledger.Cents
		description string
		class       int64
	}
	postings := []posting{{b.Debit, 0, b.Amount, "", 0}, {b.Credit, 1, b.Amount, "", 0}}
	bankSide := 1
	if b.Type == "deposit" {
		bankSide = 0
	}
	postings[1-bankSide].class = b.ClassID
	if len(b.Lines) > 0 {
		postings = []posting{postings[bankSide]}
		for _, line := range b.Lines {
			if line.AccountID == b.bankID() {
				return "", &actionError{"Split lines cannot use the bank account itself."}
			}
			postings = append(postings, posting{line.AccountID, 1 - bankSide, line.Amount, line.Description, line.ClassID})
		}
		if b.Type == "card_payment" {
			out = append(out, fmt.Sprintf("%d separate card transfers, total %s.", len(b.Lines), money(c, b.Amount)))
		}
	}
	for _, post := range postings {
		i, id := post.side, post.id
		a, err := resolveByID(app, t, "accounts", id)
		if err != nil || !a.GetBool("is_active") {
			return "", &actionError{"All accounts must be active."}
		}
		subtype := a.GetString("subtype")
		switch subtype {
		case "accounts_receivable", "accounts_payable", "undeposited_funds", "retained_earnings":
			return "", &actionError{"A system/control account cannot be used here."}
		}
		if code := a.GetString("currency_code"); code != "" && !strings.EqualFold(code, c.GetString("currency_code")) {
			return "", &actionError{"Only home-currency accounts are supported."}
		}
		role := bankSides[b.Type][i]
		if (role == "bank_account" && subtype != "bank") || (role == "card_account" && subtype != "credit_card") || (b.Type == "transfer" && !ledger.MCPTransferAccount(c, a)) {
			return "", &actionError{"Invalid account type for " + role + "."}
		}
		if post.amount < 0 {
			i = 1 - i
			post.amount = -post.amount
		}
		label := fmt.Sprintf("%s: %s (ID %d) %s", []string{"Debit", "Credit"}[i], accountLabel(a), id, money(c, post.amount))
		if post.description != "" {
			label += " — " + post.description
		}
		if post.class != 0 {
			class, err := resolveByID(app, t, ledger.CollectionClassifications, post.class)
			if err != nil || !class.GetBool("is_active") {
				return "", &actionError{"The class must be active."}
			}
			label += fmt.Sprintf(" — Class: %s (ID %d)", class.GetString("name"), post.class)
		}
		out = append(out, label)
	}
	if b.Type == "check" {
		if b.Payee == "" || b.CheckNumber == "" || utf8.RuneCountInString(b.Payee) > 255 || utf8.RuneCountInString(b.CheckNumber) > 40 || strings.ContainsAny(b.Payee+b.CheckNumber, "\r\n\x00") {
			return "", &actionError{"Provide a valid payee and check number."}
		}
		out = append(out, "Payee: "+b.Payee, "Check number: "+b.CheckNumber)
	}
	return lines(out)
}

// The outer confirmation transaction covers both the removal and replacement.
// Any failure in the native banking service rolls back the journal change too.
func commitChange(ctx context.Context, app core.App, svc *ledger.Service, t *access.AuthorizedTenant, p proposalPayload) (string, error) {
	c, actor := t.Company.Id, t.Principal
	result := ""
	if src := p.Source; src != nil {
		err := editlock.GuardMachineWrite(app, c, editlock.ResourceJournalEntries, src.RecordID, func() error {
			if !p.Post {
				result = "Deleted draft journal. "
				return svc.DeleteDraftJournal(ctx, actor, c, src.ID, src.Revision)
			}
			r, err := svc.Execute(ctx, actor, c, ledger.Command{Action: ledger.ActionVoid, EntryID: src.ID, Revision: src.Revision, Date: p.Date, ConfirmWarnings: true})
			result = fmt.Sprintf("Voided journal with reversal ID %d. ", r.ReversalID)
			return err
		})
		if err != nil || p.Bank == nil {
			return result, err
		}
	}
	b := p.Bank
	var id int64
	var err error
	switch b.Type {
	case "deposit":
		input := ledger.V1DepositSaveInput{Post: p.Post, BankAccountID: b.Debit, DepositDate: p.Date, Memo: p.Memo}
		for _, line := range b.offsets(p.Memo) {
			input.Lines = append(input.Lines, ledger.V1DepositLineInput{AccountID: line.AccountID, AmountCents: line.Amount, AmountSet: true, Description: line.Description, ClassID: line.ClassID})
		}
		id, err = svc.V1CreateDeposit(ctx, actor, c, input)
	case "check":
		input := ledger.V1ChequeSaveInput{Post: p.Post, BankAccountID: b.Credit, ChequeDate: p.Date, ChequeNo: b.CheckNumber, PayeeName: b.Payee, Memo: p.Memo}
		for _, line := range b.offsets(p.Memo) {
			input.Lines = append(input.Lines, ledger.V1ChequeLineInput{AccountID: line.AccountID, AmountCents: line.Amount, Description: line.Description, ClassID: line.ClassID})
		}
		id, err = svc.V1CreateCheque(ctx, actor, c, input)
	case "transfer", "card_payment":
		var ids []int64
		for _, line := range b.offsets("") {
			memo := p.Memo
			if line.Description != "" && line.Description != memo {
				memo = strings.TrimSpace(memo + " " + line.Description)
			}
			tr, e := svc.SaveTransfer(ctx, actor, c, ledger.TransferInput{FromAccountID: b.Credit, ToAccountID: line.AccountID, TransferDate: p.Date, FromAmountCents: line.Amount, ToAmountCents: line.Amount, Memo: memo})
			if e != nil {
				return "", e
			}
			id = tr.ID
			if p.Post {
				if _, e = svc.PostTransfer(ctx, actor, c, id); e != nil {
					return "", e
				}
			}
			ids = append(ids, id)
		}
		if len(ids) > 1 {
			return result + fmt.Sprintf("Created card transfers (IDs %v).", ids), nil
		}
	default:
		return "", errInvalidArguments
	}
	if err != nil {
		return "", err
	}
	return result + fmt.Sprintf("Created %s (ID %d).", strings.ReplaceAll(b.Type, "_", " "), id), nil
}
