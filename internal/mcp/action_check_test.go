package mcp

import (
	"maps"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func TestMCPCheckChanges(t *testing.T) {
	f, full := bankFixture(t)
	key := f.credential(2, []string{"cheques:write"}, time.Time{}, time.Time{})
	call := func(tool string, args map[string]any) toolResult { return f.call(UnifiedPath, key, tool, args) }
	confirm := func(token string) toolResult { return call("confirm-proposal-tool", map[string]any{"token": token}) }
	commit := func(proposal toolResult) {
		t.Helper()
		token := proposedToken(t, proposal)
		if r := confirm(token); r.IsError {
			t.Fatal(r.Content[0].Text)
		} else if again := confirm(token); again.IsError || again.Content[0].Text != r.Content[0].Text {
			t.Fatal("confirmation did not replay")
		}
	}
	create := func(number string, post bool) *core.Record {
		t.Helper()
		commit(call("propose-check-tool", map[string]any{"date": "2026-01-06", "amount": 45, "payee": "Pitney Bowes", "check_number": number, "bank_account_id": 3001, "expense_account_id": 3003, "post": post}))
		ch, err := f.app.FindFirstRecordByData("cheques", "cheque_no", number)
		if err != nil {
			t.Fatal(err)
		}
		return ch
	}
	ch := create("1001", true)
	je, err := f.app.FindRecordById("journal_entries", ch.GetString("journal_entry"))
	if err != nil {
		t.Fatal(err)
	}
	// Imported checks also carry a public-ID backlink.
	je.Set("has_source_public_id", true)
	je.Set("source_public_id", publicID(ch))
	je.Set("entry_no", "JE-007236")
	if err := f.app.Save(je); err != nil {
		t.Fatal(err)
	}
	const renumber = "propose-renumber-check-tool"
	const void = "propose-void-check-tool"
	assertActionError(t, f.call(UnifiedPath, full, "propose-delete-journal-entry-tool", map[string]any{"entry_no": "JE-007236"}), renumber)
	proposal := call(renumber, map[string]any{"entry_no": "JE-007236", "new_check_number": "DR-1001"})
	for _, text := range []string{"1001", "DR-1001", "Pitney Bowes", "JE-007236"} {
		if !strings.Contains(proposal.Content[0].Text, text) {
			t.Fatal(proposal.Content[0].Text)
		}
	}
	stale := proposedToken(t, call(void, map[string]any{"check_number": "1001"}))
	commit(proposal)
	updated, err := f.app.FindRecordById("cheques", ch.Id)
	if err != nil || updated.GetString("cheque_no") != "DR-1001" || updated.GetString("journal_entry") != je.Id || actionCount(t, f, "journal_entries") != 1 {
		t.Fatal("renumber changed linked journal or failed")
	}
	if !confirm(stale).IsError {
		t.Fatal("stale void allowed")
	}
	limited := f.credential(3, []string{"journal-entries:write"}, time.Time{}, time.Time{})
	assertActionError(t, f.call(UnifiedPath, limited, renumber, map[string]any{"entry_no": "JE-007236", "new_check_number": "DR-2"}), "does not have permission")
	draft := create("1002", false)
	assertActionError(t, call(void, map[string]any{"check_id": publicID(draft)}), "posted")
	assertActionError(t, call(renumber, map[string]any{"check_id": publicID(draft), "new_check_number": "DR-1001"}), "already been used")
	commit(call(void, map[string]any{"entry_no": "JE-007236"}))
	updated, err = f.app.FindRecordById("cheques", ch.Id)
	if err != nil || updated.GetString("status") != "voided" || actionCount(t, f, "journal_entries") != 2 {
		t.Fatal("void did not reverse journal")
	}
	ch = create("1003", true)
	line, err := f.app.FindFirstRecordByData("journal_lines", "journal_entry", ch.GetString("journal_entry"))
	if err != nil {
		t.Fatal(err)
	}
	token := proposedToken(t, call(renumber, map[string]any{"check_number": "1003", "new_check_number": "DR-1003"}))
	line.Set("cleared_at", time.Now().UTC())
	if err := f.app.Save(line); err != nil {
		t.Fatal(err)
	}
	assertActionError(t, confirm(token), "cleared")
	assertActionError(t, call(void, map[string]any{"check_number": "1003"}), "cleared")
}

func TestMixedCheckConversion(t *testing.T) {
	f, key := bankFixture(t)
	const date = "2026-11-02"
	// Signed check amounts exclude the bank, which receives the balancing credit.
	expected := map[string]int64{"405": 19500, "611": 1810, "421": -10000, "406": -7994, "101": -3316}
	var journal, split []map[string]any
	for i, code := range []string{"405", "611", "421", "406", "101"} {
		kind, subtype, normal := "income", "income", "credit"
		if code == "611" {
			kind, subtype, normal = "expense", "expense", "debit"
		}
		if code == "101" {
			kind, subtype, normal = "asset", "bank", "debit"
		}
		id := 5000 + i
		f.save("accounts", map[string]any{"company": f.company.Id, "public_id": id, "name": "Account " + code, "code": code, "type": kind, "subtype": subtype, "normal_balance": normal, "is_active": true})
		amount := expected[code]
		journal = append(journal, map[string]any{"account_id": id, "debit_cents": max(amount, 0), "credit_cents": max(-amount, 0)})
		if code != "101" {
			split = append(split, map[string]any{"account": code, "amount_cents": amount})
		}
	}
	commit := func(tool string, args map[string]any) {
		t.Helper()
		token := proposedToken(t, f.call(UnifiedPath, key, tool, args))
		r := f.call(UnifiedPath, key, "confirm-proposal-tool", map[string]any{"token": token})
		if r.IsError {
			t.Fatal(r.Content[0].Text)
		}
	}
	commit("propose-journal-entry-tool", map[string]any{"entry_date": date, "lines": journal})
	entry, err := f.app.FindFirstRecordByData("journal_entries", "entry_date", date)
	if err != nil {
		t.Fatal(err)
	}
	entry.Set("entry_no", "JE-007492")
	if err := f.app.Save(entry); err != nil {
		t.Fatal(err)
	}
	commit("propose-convert-journal-entry-tool", map[string]any{"entry_no": "JE-007492", "target_type": "check", "check_number": "1001", "payee": "Fixture"})
	if actionCount(t, f, "cheques") != 1 || actionCount(t, f, "deposits") != 0 {
		t.Fatal("expected a single check")
	}
	commit("propose-check-tool", map[string]any{"date": date, "bank_account": "101", "lines": split, "amount_cents": 3316, "check_number": "1002", "payee": "Fixture"})
	for _, no := range []string{"1001", "1002"} {
		ch, err := f.app.FindFirstRecordByData("cheques", "cheque_no", no)
		if err != nil || ch.GetInt64("amount_cents") != 3316 || ch.GetString("status") != "posted" || ch.GetString("cheque_date") != date {
			t.Fatalf("incorrect check %s: %v", no, err)
		}
		rows, err := f.app.FindRecordsByFilter("journal_lines", "journal_entry = {:id}", "", 0, 0, dbx.Params{"id": ch.GetString("journal_entry")})
		if err != nil || len(rows) != 5 {
			t.Fatalf("posted %d lines: %v", len(rows), err)
		}
		got := map[string]int64{}
		for _, row := range rows {
			a, err := f.app.FindRecordById("accounts", row.GetString("account"))
			if err != nil {
				t.Fatal(err)
			}
			got[a.GetString("code")] = row.GetInt64("debit_cents") - row.GetInt64("credit_cents")
		}
		if !maps.Equal(got, expected) {
			t.Fatalf("wrong posting: %v", got)
		}
	}
}
