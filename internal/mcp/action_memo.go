package mcp

import (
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

// memoEdit is one posted transaction in an edit_memo or set_class proposal.
type memoEdit struct {
	Kind                       string
	ID                         int64
	Document, Journal, Updated string
	Revision                   int64
	Header                     string
	Lines                      []memoLine
}
type memoLine struct {
	Number                int
	Source, Posting, Text string
	// ClassID is the new class of a set_class line, or 0 to clear it.
	ClassID int64 `json:",omitempty"`
}

type memoDocument struct {
	kind              string
	doc, entry        *core.Record
	details, postings []*core.Record
}

func memoLockError(err, fallback error) error {
	switch {
	case errors.Is(err, ledger.ErrMCPCleared):
		return &actionError{"A journal line has been marked cleared. This change is blocked."}
	case errors.Is(err, ledger.ErrMCPReconciled):
		return &actionError{"A journal line is locked by a completed reconciliation."}
	default:
		return fallback
	}
}

var memoResources = map[string]string{"deposit": "deposits", "cheque": "cheques", "transfer": "transfers", "journal": "journal_entries"}

// Resolve the owner before choosing a permission. A journal write grant
// never grants permission to modify a linked banking document.
func (s server) loadMemoDocument(app core.App, t *access.AuthorizedTenant, kind string, id int64, no string) (memoDocument, error) {
	var m memoDocument
	missing := &actionError{"No matching posted transaction was found."}
	if no != "" {
		entries, err := records(app, t, "journal_entries", "entry_no = {:no}", "", 2, dbx.Params{"no": no})
		if err != nil || len(entries) != 1 {
			return m, missing
		}
		m.entry = entries[0]
		kind = m.entry.GetString("source_kind")
		if kind == "" {
			kind = "journal"
			id = publicID(m.entry)
		}
	}
	collection, ok := memoResources[kind]
	if !ok {
		return m, &actionError{"Only deposits, checks, transfers and manual journal entries support memo edits."}
	}
	section, ability := auth.SectionBanking, collection+":write"
	if kind == "journal" {
		section, ability = auth.SectionAccounting, "journal-entries:write"
	}
	if !s.allowed(app, t, []string{ability}, []auth.Section{section}) {
		return m, &actionError{"This credential does not have permission to edit this transaction's memos."}
	}
	m.kind = kind
	if kind == "journal" {
		j, rows, err := ledger.MCPManualJournal(app, t, id)
		if err != nil {
			return m, memoLockError(err, &actionError{"Select a manual journal. For a linked transaction use its entry_no."})
		}
		if !j.GetBool("is_posted") {
			return m, missing
		}
		m.doc, m.entry, m.details, m.postings = j, j, rows, rows
		return m, nil
	}
	filter, params := "public_id = {:id}", dbx.Params{"id": id}
	if m.entry != nil {
		filter, params = "journal_entry = {:je}", dbx.Params{"je": m.entry.Id}
	}
	docs, err := records(app, t, collection, filter, "", 2, params)
	if err != nil || len(docs) != 1 {
		return m, missing
	}
	m.doc = docs[0]
	m.entry, m.postings, err = ledger.MCPBankMemoJournal(app, t, m.doc, kind)
	if err != nil {
		return m, memoLockError(err, missing)
	}
	if kind == "transfer" {
		// Exclude any generated exchange gain/loss line.
		for _, j := range m.postings {
			if a := j.GetString("account"); a == m.doc.GetString("from_account") || a == m.doc.GetString("to_account") {
				m.details = append(m.details, j)
			}
		}
		if len(m.details) != 2 || m.details[0].GetString("account") == m.details[1].GetString("account") {
			return m, missing
		}
	} else {
		m.details, err = records(app, t, kind+"_lines", kind+" = {:doc}", "line_order,public_id", 0, dbx.Params{"doc": m.doc.Id})
	}
	return m, err
}

func memoAmount(j *core.Record) int64 {
	if j.GetString("currency_code") != "" {
		return j.GetInt64("foreign_debit_cents") - j.GetInt64("foreign_credit_cents")
	}
	return j.GetInt64("debit_cents") - j.GetInt64("credit_cents")
}

func (m memoDocument) posting(n int) (*core.Record, error) {
	if n < 1 || n > len(m.details) {
		return nil, &actionError{"Invalid line_number for this transaction."}
	}
	d := m.details[n-1]
	if m.kind == "journal" || m.kind == "transfer" {
		return d, nil
	}
	account := d.GetString("account")
	if account == "" || account == m.doc.GetString("bank_account") || d.GetString("customer_receipt") != "" || d.GetString("sales_receipt") != "" {
		return nil, &actionError{"Select a direct account line, excluding bank and receipt lines."}
	}
	amount := d.GetInt64("amount_cents")
	index := n - 1
	if m.kind == "deposit" {
		amount = -amount
		index++
	}
	// Native checks post detail lines before tax and bank lines. A
	// nonrecoverable tax can increase the absolute posted amount.
	if !m.entry.GetBool("has_source_public_id") && index < len(m.postings) {
		j := m.postings[index]
		value := memoAmount(j)
		tax, secondary := d.GetInt64("tax_cents"), d.GetInt64("secondary_tax_cents")
		if amount != 0 && j.GetString("account") == account && j.GetString("memo") == d.GetString("description") &&
			(value == amount || value == amount+tax || value == amount+secondary || value == amount+tax+secondary) {
			return j, nil
		}
	}
	// Imported documents may have a different order. Require a unique match.
	var match *core.Record
	ambiguous := &actionError{"Cannot uniquely match the source line to its journal posting."}
	for _, other := range m.details {
		if other.Id != d.Id && other.GetString("account") == account && other.GetInt64("amount_cents") == d.GetInt64("amount_cents") {
			return nil, ambiguous
		}
	}
	for _, j := range m.postings {
		if j.GetString("account") == account && memoAmount(j) == amount {
			if match != nil {
				return nil, ambiguous
			}
			match = j
		}
	}
	if match == nil {
		return nil, ambiguous
	}
	return match, nil
}

func (m memoDocument) selectLine(app core.App, t *access.AuthorizedTenant, row arguments) (int, error) {
	if len(row["line_number"]) > 0 {
		n := row.number("line_number", 0)
		if len(row["account"])+len(row["account_id"]) > 0 || n < 1 {
			return 0, errInvalidArguments
		}
		return n, nil
	}
	if len(row["account"])+len(row["account_id"]) == 0 && (m.kind == "transfer" || m.kind == "journal") {
		return 0, nil
	}
	a, err := resolveBankAccount(app, t, row, "account")
	if err != nil {
		return 0, &actionError{"Select a line by account, account_id or line_number."}
	}
	n := 0
	for i, d := range m.details {
		if d.GetString("account") == a.Id {
			if n != 0 {
				return 0, &actionError{"Account appears more than once. Specify line_number instead."}
			}
			n = i + 1
		}
	}
	if n == 0 {
		return 0, &actionError{"The account is not on this transaction."}
	}
	return n, nil
}

// inPlaceEdit reports a kind that changes text or classes on posted
// transactions. Each one checks permission per transaction, not per tool.
func inPlaceEdit(kind string) bool { return kind == "edit_memo" || kind == "set_class" }

// editBatch collects the edits of one proposal, one memoEdit per transaction.
type editBatch struct {
	s        server
	app      core.App
	t        *access.AuthorizedTenant
	p        *proposalPayload
	kind, no string
	id       int64
	indices  map[string]int
	loaded   map[string]memoDocument
	used     map[string]bool
}

func (s server) newEditBatch(app core.App, t *access.AuthorizedTenant, p *proposalPayload, args arguments) (*editBatch, error) {
	b := &editBatch{s: s, app: app, t: t, p: p, no: args.text("entry_no"),
		indices: map[string]int{}, loaded: map[string]memoDocument{}, used: map[string]bool{}}
	if len(args["entry_no"]) > 0 && b.no == "" {
		return nil, errInvalidArguments
	}
	for field, k := range map[string]string{"deposit_id": "deposit", "check_id": "cheque", "transfer_id": "transfer", "entry_id": "journal"} {
		if len(args[field]) == 0 {
			continue
		}
		if b.id != 0 || b.no != "" || args.number(field, 0) <= 0 {
			return nil, errInvalidArguments
		}
		b.kind, b.id = k, int64(args.number(field, 0))
	}
	return b, nil
}

// document loads the transaction a row names. The edit pointer is valid until
// the next call.
func (b *editBatch) document(row arguments) (memoDocument, *memoEdit, error) {
	key := b.no
	if len(row["entry_no"]) > 0 {
		if b.id > 0 || b.no != "" {
			return memoDocument{}, nil, errInvalidArguments
		}
		key = row.text("entry_no")
	}
	if key == "" && b.id == 0 {
		return memoDocument{}, nil, &actionError{"Provide one transaction ID, entry_no, or entry_no on every batch line."}
	}
	m, ok := b.loaded[key]
	if !ok {
		var err error
		m, err = b.s.loadMemoDocument(b.app, b.t, b.kind, b.id, key)
		if err != nil {
			return m, nil, err
		}
		b.loaded[key] = m
		b.indices[key] = len(b.p.MemoEdits)
		b.p.MemoEdits = append(b.p.MemoEdits, memoEdit{Kind: m.kind, ID: publicID(m.doc), Document: m.doc.Id, Journal: m.entry.Id, Revision: m.entry.GetInt64("revision"), Updated: m.doc.GetString("updated")})
		if date := m.entry.GetString("entry_date"); b.p.Date == "" || date < b.p.Date {
			b.p.Date = date
		}
	}
	return m, &b.p.MemoEdits[b.indices[key]], nil
}

func (b *editBatch) addLine(m memoDocument, edit *memoEdit, line memoLine) error {
	j, err := m.posting(line.Number)
	if err != nil {
		return err
	}
	if b.used[j.Id] {
		return &actionError{"A journal line may only be edited once per proposal."}
	}
	b.used[j.Id] = true
	line.Source, line.Posting = m.details[line.Number-1].Id, j.Id
	edit.Lines = append(edit.Lines, line)
	return nil
}

func (s server) prepareMemoEdits(app core.App, t *access.AuthorizedTenant, args arguments) (proposalPayload, error) {
	p := proposalPayload{Kind: "edit_memo"}
	var rows []arguments
	if len(args["memo"]) > 0 && len(args["lines"]) == 0 {
		rows = []arguments{{"memo": args["memo"]}}
	} else if len(args["memo"]) > 0 || json.Unmarshal(args["lines"], &rows) != nil || len(rows) == 0 || len(rows) > 200 {
		return p, &actionError{"Provide one shared memo or 1 to 200 line edits."}
	}
	batch, err := s.newEditBatch(app, t, &p, args)
	if err != nil {
		return p, err
	}
	for _, row := range rows {
		for field := range row {
			switch field {
			case "account", "account_id", "entry_no", "line_number", "memo":
			default:
				return p, &actionError{"Only the memo can be changed. Omit other transaction fields."}
			}
		}
		text := row.text("memo")
		if text == "" || strings.ContainsRune(text, 0) || utf8.RuneCountInString(text) > 1000 {
			return p, &actionError{"Provide a memo of 1 to 1000 characters."}
		}
		m, edit, err := batch.document(row)
		if err != nil {
			return p, err
		}
		n, err := m.selectLine(app, t, row)
		if err != nil {
			return p, err
		}
		numbers := []int{n}
		if n == 0 {
			if edit.Header != "" {
				return p, errInvalidArguments
			}
			edit.Header = text
			if m.kind == "journal" {
				continue
			}
			text = ledger.MCPTransferMemo(m.doc.GetString("transfer_no"), text)
			numbers = []int{1, 2}
		}
		for _, number := range numbers {
			if err := batch.addLine(m, edit, memoLine{Number: number, Text: text}); err != nil {
				return p, err
			}
		}
	}
	return p, nil
}

// reloadEdit returns the transaction with its heading, or an error when it
// changed after the proposal.
func (s server) reloadEdit(app core.App, t *access.AuthorizedTenant, edit memoEdit) (memoDocument, string, error) {
	m, err := s.loadMemoDocument(app, t, edit.Kind, edit.ID, "")
	if err != nil {
		return m, "", err
	}
	if m.doc.Id != edit.Document || m.entry.Id != edit.Journal || m.entry.GetInt64("revision") != edit.Revision || m.doc.GetString("updated") != edit.Updated {
		return m, "", &actionError{"The transaction changed. Request a fresh proposal."}
	}
	label := map[string]string{"cheque": "Check", "journal": "Journal", "deposit": "Deposit", "transfer": "Transfer"}[m.kind]
	if m.kind != "journal" {
		label += " " + m.doc.GetString(m.kind+"_no")
	}
	return m, fmt.Sprintf("%s • %s (ID %d) • %s", m.entry.GetString("entry_date"), label, edit.ID, m.entry.GetString("entry_no")), nil
}

// editRefs collects the accounts and tax codes the period locks depend on.
type editRefs struct{ accounts, taxes []int64 }

// reloadLine returns the source line, its posting and a label for the preview.
func (m memoDocument) reloadLine(app core.App, t *access.AuthorizedTenant, line memoLine, refs *editRefs) (d, j *core.Record, label string, err error) {
	j, err = m.posting(line.Number)
	if err != nil || j.Id != line.Posting || m.details[line.Number-1].Id != line.Source {
		return nil, nil, "", &actionError{"The lines changed. Request a fresh proposal."}
	}
	d = m.details[line.Number-1]
	a, err := app.FindRecordById("accounts", j.GetString("account"))
	if err != nil || a.GetString("company") != t.Company.Id {
		return nil, nil, "", errInvalidArguments
	}
	refs.accounts = append(refs.accounts, publicID(a))
	for _, field := range []string{"tax_code", "secondary_tax_code"} {
		if id := d.GetString(field); id != "" {
			tax, err := app.FindRecordById("tax_codes", id)
			if err != nil || tax.GetString("company") != t.Company.Id {
				return nil, nil, "", errInvalidArguments
			}
			refs.taxes = append(refs.taxes, publicID(tax))
		}
	}
	amount := memoAmount(j)
	if m.kind == "deposit" || m.kind == "cheque" {
		amount = d.GetInt64("amount_cents")
	}
	currency := display(j.GetString("currency_code"), t.Company.GetString("currency_code"))
	return d, j, fmt.Sprintf("Line %d • %s • %s", line.Number, accountLabel(a), moneyInCurrency(currency, ledger.Cents(amount))), nil
}

func editPreview(out []string) (string, error) {
	preview := strings.Join(out, "\n")
	if len(preview) > 60000 {
		return "", &actionError{"Preview too large. Split the edits into smaller batches."}
	}
	return preview, nil
}

func (s server) previewMemoEdits(app core.App, t *access.AuthorizedTenant, p proposalPayload) (string, error) {
	out := []string{"Edit memos only. No repost or balance change."}
	for _, edit := range p.MemoEdits {
		m, heading, err := s.reloadEdit(app, t, edit)
		if err != nil {
			return "", err
		}
		out = append(out, heading)
		changed := false
		if edit.Header != "" {
			old := m.doc.GetString("memo")
			changed = old != edit.Header
			out = append(out, fmt.Sprintf("Memo: %q → %q", old, edit.Header))
		}
		var refs editRefs
		for _, line := range edit.Lines {
			d, j, label, err := m.reloadLine(app, t, line, &refs)
			if err != nil {
				return "", err
			}
			old := j.GetString("memo")
			if m.kind == "deposit" || m.kind == "cheque" {
				old = d.GetString("description")
			}
			changed = changed || old != line.Text || j.GetString("memo") != line.Text
			before := fmt.Sprintf("%q", old)
			if j.GetString("memo") != old {
				before += fmt.Sprintf(" (journal %q)", j.GetString("memo"))
			}
			out = append(out, fmt.Sprintf("%s: %s → %q", label, before, line.Text))
		}
		if !changed {
			return "", &actionError{"This transaction already has the requested memos."}
		}
		if err := ledger.CheckMCPWriteLocks(app, t, m.entry.GetString("entry_date"), refs.accounts, refs.taxes); err != nil {
			return "", actionLedgerError(err)
		}
	}
	return editPreview(out)
}

func saveEditField(app core.App, t *access.AuthorizedTenant, collection, id, field, resource, value string) error {
	rec, err := app.FindRecordById(collection, id)
	if err != nil {
		return err
	}
	rec.Set(field, value)
	return ledger.SaveObservedModelUpdate(app, t, rec, resource)
}

func applyMemoEdit(app core.App, t *access.AuthorizedTenant, e memoEdit) error {
	if e.Kind == "transfer" && e.Header != "" {
		if err := saveEditField(app, t, "transfers", e.Document, "memo", "transfer", e.Header); err != nil {
			return err
		}
	}
	for _, line := range e.Lines {
		if e.Kind == "deposit" || e.Kind == "cheque" {
			if err := saveEditField(app, t, e.Kind+"_lines", line.Source, "description", e.Kind+"_line", line.Text); err != nil {
				return err
			}
		}
		if err := saveEditField(app, t, "journal_lines", line.Posting, "memo", "journal_line", line.Text); err != nil {
			return err
		}
	}
	j, err := app.FindRecordById("journal_entries", e.Journal)
	if err != nil {
		return err
	}
	j.Set("revision", e.Revision+1)
	if e.Kind == "journal" && e.Header != "" {
		j.Set("memo", e.Header)
		return ledger.SaveObservedModelUpdate(app, t, j, "journal_entry")
	}
	return app.Save(j)
}

// Confirmation revalidates permissions and mappings within this transaction.
func commitEdits(app core.App, t *access.AuthorizedTenant, p proposalPayload) (string, error) {
	apply, noun := applyMemoEdit, "memos"
	if p.Kind == "set_class" {
		apply, noun = applyClassEdit, "classes"
	}
	for _, edit := range p.MemoEdits {
		write := func() error {
			return editlock.GuardMachineWrite(app, t.Company.Id, editlock.ResourceJournalEntries, edit.Journal, func() error { return apply(app, t, edit) })
		}
		var err error
		if edit.Kind == "journal" {
			err = write()
		} else {
			err = editlock.GuardMachineWrite(app, t.Company.Id, memoResources[edit.Kind], edit.Document, write)
		}
		if err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("Updated %s on %d transactions.", noun, len(p.MemoEdits)), nil
}
