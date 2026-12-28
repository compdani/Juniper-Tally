package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/editlock"
	"github.com/compdani/lineledger/internal/ledger"
)

var checkSelectors = []field{
	{"check_id", "integer", "Existing check API ID. Supply exactly one selector."},
	{"check_number", "string", "Exact current check number, if unique in this company."},
	{"entry_no", "string", "Exact linked journal number from the transactions report."},
}

type checkChange struct {
	ID                                      int64
	RecordID, Updated, JournalID, NewNumber string
}

func isCheckChange(kind string) bool { return kind == "renumber_check" || kind == "void_check" }

func prepareCheckChange(app core.App, t *access.AuthorizedTenant, p proposalPayload, args arguments) (proposalPayload, error) {
	var filter string
	var value any
	for _, selector := range checkSelectors {
		if _, ok := args[selector.name]; !ok {
			continue
		}
		if filter != "" {
			return p, errInvalidArguments
		}
		switch selector.name {
		case "check_id":
			id := args.number("check_id", 0)
			if id <= 0 {
				return p, errInvalidArguments
			}
			filter, value = "public_id = {:value}", id
		case "check_number":
			filter, value = "cheque_no = {:value}", args.text("check_number")
		case "entry_no":
			filter, value = "journal_entry.entry_no = {:value}", args.text("entry_no")
		}
	}
	if filter == "" || value == "" {
		return p, &actionError{"Supply one check_id, check_number or linked entry_no."}
	}
	checks, err := records(app, t, "cheques", filter, "", 2, dbx.Params{"value": value})
	if err != nil || len(checks) != 1 {
		return p, &actionError{"No unique matching check was found. Use the check API ID."}
	}
	ch := checks[0]
	p.Check = &checkChange{ID: publicID(ch), RecordID: ch.Id, Updated: ch.GetString("updated"), JournalID: ch.GetString("journal_entry")}
	p.Date = ch.GetString("cheque_date")
	if p.Kind == "void_check" {
		p.Date = companyToday(t.Company).Format(time.DateOnly)
	} else {
		n := args.text("new_check_number")
		if n == "" || strings.IndexFunc(n, unicode.IsControl) >= 0 || utf8.RuneCountInString(n) > 40 || n == ch.GetString("cheque_no") {
			return p, &actionError{"Provide a different new_check_number of 1 to 40 characters."}
		}
		p.Check.NewNumber = n
	}
	return p, nil
}

func previewCheckChange(app core.App, t *access.AuthorizedTenant, p proposalPayload) (string, error) {
	change := p.Check
	if change == nil {
		return "", errInvalidArguments
	}
	ch, err := resolveByID(app, t, "cheques", change.ID)
	if err != nil || ch.Id != change.RecordID || ch.GetString("updated") != change.Updated || ch.GetString("journal_entry") != change.JournalID {
		return "", &actionError{"The check changed or is unavailable. Request a new proposal."}
	}
	je, err := ledger.MCPCheckJournal(app, t, ch)
	if errors.Is(err, ledger.ErrJournalConflict) {
		return "", &actionError{"The check is cleared or reconciled. Neither renumbering nor voiding is permitted."}
	}
	if err != nil {
		return "", &actionError{"The check is voided, linked to another transaction or missing a valid journal."}
	}
	bank, err := app.FindRecordById("accounts", ch.GetString("bank_account"))
	if err != nil || bank.GetString("company") != t.Company.Id {
		return "", errInvalidArguments
	}
	currency := display(bank.GetString("currency_code"), t.Company.GetString("currency_code"))
	out := []string{
		fmt.Sprintf("%s check %s (ID %d) dated %s", title(ch.GetString("status")), ch.GetString("cheque_no"), change.ID, ch.GetString("cheque_date")),
		"Payee: " + ch.GetString("payee_name"),
		"Bank: " + accountLabel(bank),
		"Amount: " + moneyInCurrency(currency, ledger.Cents(ch.GetInt64("amount_cents"))),
		"Memo: " + ch.GetString("memo"),
	}
	if warn := t.Company.GetString("warn_date"); warn != "" && p.Date <= warn {
		out = append(out, "WARNING: This change is on or before the accounting warning date ("+warn+").")
	}
	if je != nil {
		out = append(out, "Linked journal: "+je.GetString("entry_no"))
	}
	if p.Kind == "void_check" {
		if je == nil {
			return "", &actionError{"Only a posted check can be voided."}
		}
		if p.Date != companyToday(t.Company).Format(time.DateOnly) {
			return "", &actionError{"The reversal date has changed. Request a fresh proposal."}
		}
		out = append(out, "Void this check and reverse its journal on "+p.Date+".")
	} else {
		taken, err := ledger.ChequeNumberTaken(app, t.Company.Id, bank.Id, change.NewNumber, ch.Id)
		if err != nil {
			return "", err
		}
		if taken {
			return "", &actionError{"That check number has already been used on this bank account."}
		}
		out = append(out, "Change only the check number to "+change.NewNumber+". The journal and balances stay unchanged.")
	}
	return lines(out)
}

func commitCheckChange(ctx context.Context, app core.App, svc *ledger.Service, t *access.AuthorizedTenant, p proposalPayload) (string, error) {
	change := p.Check
	var result string
	err := editlock.GuardMachineWrite(app, t.Company.Id, editlock.ResourceCheques, change.RecordID, func() error {
		if p.Kind == "void_check" {
			// Preview in this transaction requires a posted check with a linked journal.
			r, err := svc.V1DeleteCheque(ctx, t.Principal, t.Company.Id, change.ID)
			if err != nil {
				return err
			}
			if !r.Voided {
				return ledger.ErrDocumentConflict
			}
			result = fmt.Sprintf("Voided check ID %d.", change.ID)
			return nil
		}
		ch, err := resolveByID(app, t, "cheques", change.ID)
		if err != nil {
			return err
		}
		ch.Set("cheque_no", change.NewNumber)
		result = fmt.Sprintf("Renumbered check ID %d to %s.", change.ID, change.NewNumber)
		return ledger.SaveObservedModelUpdate(app, t, ch, "cheque")
	})
	return result, err
}
