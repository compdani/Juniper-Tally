package mcp

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"strings"
	"testing"
	"time"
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
