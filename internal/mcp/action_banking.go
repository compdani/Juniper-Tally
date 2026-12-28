package mcp

import (
	"context"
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
	return fields
}

type bankProposal struct {
	Type               string
	Debit, Credit      int64
	Amount             ledger.Cents
	Payee, CheckNumber string
}

type journalSource struct {
	ID, Revision int64
	RecordID     string
}

func isBanking(kind string) bool { _, ok := bankSides[kind]; return ok }

func (s server) canBank(app core.App, t *access.AuthorizedTenant, kind string) bool {
	for _, spec := range actions {
		if spec.kind == kind && isBanking(kind) {
			return s.allowed(app, t, []string{spec.ability}, []auth.Section{spec.section})
		}
	}
	return false
}

// Keep numeric account codes separate from API IDs. A partial name or an
// ambiguous reference must never select an account for a banking write.
func resolveBankAccount(app core.App, t *access.AuthorizedTenant, args arguments, key string) (*core.Record, error) {
	if _, supplied := args[key+"_id"]; supplied {
		id := args.number(key+"_id", 0)
		if id <= 0 || len(args[key]) != 0 {
			return nil, errInvalidArguments
		}
		return resolveByID(app, t, "accounts", int64(id))
	}
	value := args.text(key)
	if value == "" {
		return nil, errInvalidArguments
	}
	rows, err := records(app, t, "accounts", "code = {:value} || name = {:value}", "", 2, dbx.Params{"value": value})
	if err != nil || len(rows) != 1 {
		return nil, errInvalidArguments
	}
	return rows[0], nil
}

func prepareBank(app core.App, t *access.AuthorizedTenant, p proposalPayload, args arguments) (proposalPayload, error) {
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
	p.Bank = &bankProposal{Type: p.Kind, Debit: ids[0], Credit: ids[1], Amount: amount, Payee: args.text("payee"), CheckNumber: args.text("check_number")}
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
	if err != nil {
		return p, unavailableJournal
	}
	p.Source = &journalSource{ID: id, Revision: entry.GetInt64("revision"), RecordID: entry.Id}
	p.Date = entry.GetString("entry_date")
	p.Post = entry.GetBool("is_posted")
	p.Memo = entry.GetString("memo")
	if p.Kind == "convert_journal" {
		if len(rows) != 2 {
			return p, &actionError{"Conversion requires a two-line journal."}
		}
		b := &bankProposal{Type: args.text("target_type"), Payee: args.text("payee"), CheckNumber: args.text("check_number")}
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
			if debit > 0 {
				b.Debit = publicID(a)
				b.Amount = ledger.Cents(debit)
			} else {
				b.Credit = publicID(a)
			}
		}
		if b.Debit <= 0 || b.Credit <= 0 || b.Amount <= 0 || int64(b.Amount) != rows[0].GetInt64("credit_cents")+rows[1].GetInt64("credit_cents") {
			return p, errInvalidArguments
		}
		p.Bank = b
	}
	return p, nil
}

var unavailableJournal = &actionError{"The journal is unavailable, changed, linked to another record, reversed, cleared or reconciled."}

func previewChange(app core.App, t *access.AuthorizedTenant, p proposalPayload, out []string) (string, error) {
	c := t.Company
	if warn := c.GetString("warn_date"); warn != "" && p.Date <= warn {
		out = append(out, "WARNING: This date is on or before the accounting warning date ("+warn+").")
	}
	if src := p.Source; src != nil {
		entry, rows, err := ledger.MCPManualJournal(app, t, src.ID)
		if err != nil || entry.Id != src.RecordID || entry.GetInt64("revision") != src.Revision || entry.GetBool("is_posted") != p.Post || entry.GetString("entry_date") != p.Date || entry.GetString("memo") != p.Memo {
			return "", unavailableJournal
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
	for i, id := range []int64{b.Debit, b.Credit} {
		a, err := resolveByID(app, t, "accounts", id)
		if err != nil || !a.GetBool("is_active") {
			return "", &actionError{"Both accounts must be active."}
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
		out = append(out, fmt.Sprintf("%s: %s (ID %d) %s", []string{"Debit", "Credit"}[i], accountLabel(a), id, money(c, b.Amount)))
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
		id, err = svc.V1CreateDeposit(ctx, actor, c, ledger.V1DepositSaveInput{Post: p.Post, BankAccountID: b.Debit, DepositDate: p.Date, Memo: p.Memo, Lines: []ledger.V1DepositLineInput{{AccountID: b.Credit, AmountCents: b.Amount, AmountSet: true, Description: p.Memo}}})
	case "check":
		id, err = svc.V1CreateCheque(ctx, actor, c, ledger.V1ChequeSaveInput{Post: p.Post, BankAccountID: b.Credit, ChequeDate: p.Date, ChequeNo: b.CheckNumber, PayeeName: b.Payee, Memo: p.Memo, Lines: []ledger.V1ChequeLineInput{{AccountID: b.Debit, AmountCents: b.Amount, Description: p.Memo}}})
	case "transfer", "card_payment":
		tr, e := svc.SaveTransfer(ctx, actor, c, ledger.TransferInput{FromAccountID: b.Credit, ToAccountID: b.Debit, TransferDate: p.Date, FromAmountCents: b.Amount, ToAmountCents: b.Amount, Memo: p.Memo})
		id, err = tr.ID, e
		if err == nil && p.Post {
			_, err = svc.PostTransfer(ctx, actor, c, id)
		}
	default:
		return "", errInvalidArguments
	}
	if err != nil {
		return "", err
	}
	return result + fmt.Sprintf("Created %s (ID %d).", strings.ReplaceAll(b.Type, "_", " "), id), nil
}
