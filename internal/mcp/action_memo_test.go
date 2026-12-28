package mcp

import (
	"errors"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func TestDepositMemoEdits(t *testing.T) {
	f, _ := bankFixture(t)
	key := f.credential(2, []string{"deposits:write"}, time.Time{}, time.Time{})
	const tool = "propose-edit-memo-tool"
	confirm := func(token string) toolResult {
		return f.call(UnifiedPath, key, "confirm-proposal-tool", map[string]any{"token": token})
	}
	find := func(table, field string, value any) *core.Record {
		t.Helper()
		rec, err := f.app.FindFirstRecordByData(table, field, value)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	for i, no := range []string{"JE-007506", "JE-007507"} {
		args := map[string]any{"bank_account_id": 3001, "date": "2026-01-06", "memo": no, "lines": []map[string]any{
			{"account_id": 3002, "amount": 50, "description": "Sale"},
			{"account_id": 3002, "amount": 50, "description": "Sale"},
			{"account_id": 3003, "amount": -3.50, "description": "Fee"},
		}}
		token := proposedToken(t, f.call(UnifiedPath, key, "propose-deposit-tool", args))
		if r := confirm(token); r.IsError {
			t.Fatal(r.Content[0].Text)
		}
		d := find("deposits", "memo", no)
		je := find("journal_entries", "id", d.GetString("journal_entry"))
		je.Set("entry_no", no)
		if i == 1 {
			je.Set("source_public_id", publicID(d))
			je.Set("has_source_public_id", true)
		}
		if err := f.app.Save(je); err != nil {
			t.Fatal(err)
		}
	}
	propose := func(rows ...map[string]any) toolResult {
		return f.call(UnifiedPath, key, tool, map[string]any{"lines": rows})
	}
	fee := map[string]any{"entry_no": "JE-007506", "account": "5000", "memo": "Stripe processing fee for January 6"}
	sale := map[string]any{"entry_no": "JE-007506", "line_number": 2, "memo": "January membership renewal"}
	second := map[string]any{"entry_no": "JE-007507", "account_id": 3003, "memo": "Second payout fee"}
	assertActionError(t, propose(fee, fee), "only be edited once")
	assertActionError(t, propose(map[string]any{"entry_no": "JE-007506", "account_id": 3002, "memo": "Wrong"}), "more than once")
	assertActionError(t, propose(map[string]any{"entry_no": "JE-007506", "line_number": 5, "memo": "Wrong"}), "line_number")
	limited := f.credential(3, []string{"journal-entries:write"}, time.Time{}, time.Time{})
	assertActionError(t, f.call(UnifiedPath, limited, tool, map[string]any{"lines": []any{fee}}), "does not have permission")
	stale := proposedToken(t, propose(sale))
	r := propose(fee, sale, second)
	token := proposedToken(t, r)
	for _, part := range []string{"JE-007506", "JE-007507", "Fee", "3.50", "January membership renewal"} {
		if !strings.Contains(r.Content[0].Text, part) {
			t.Fatal(r.Content[0].Text)
		}
	}
	bank := find("accounts", "public_id", 3001)
	// Fail on the second deposit and ensure both sides of the first edit roll back.
	hook := f.app.OnRecordUpdate("journal_lines")
	h := hook.BindFunc(func(e *core.RecordEvent) error {
		if e.Record.GetString("memo") == second["memo"] {
			return errors.New("forced failure")
		}
		return e.Next()
	})
	if !confirm(token).IsError {
		t.Fatal("expected rollback")
	}
	hook.Unbind(h)
	for _, table := range []string{"deposit_lines", "journal_lines"} {
		field := "description"
		if table == "journal_lines" {
			field = "memo"
		}
		if _, err := f.app.FindFirstRecordByData(table, field, fee["memo"]); err == nil {
			t.Fatal("partial write")
		}
	}
	for range 2 {
		if res := confirm(token); res.IsError {
			t.Fatal(res.Content[0].Text)
		}
	}
	if !confirm(stale).IsError {
		t.Fatal("accepted stale edit")
	}
	for _, row := range []map[string]any{fee, sale, second} {
		d := find("deposit_lines", "description", row["memo"])
		j := find("journal_lines", "memo", row["memo"])
		entry := find("journal_entries", "entry_no", row["entry_no"])
		doc := find("deposits", "id", d.GetString("deposit"))
		if d.GetString("account") != j.GetString("account") || j.GetString("journal_entry") != entry.Id || doc.GetString("journal_entry") != entry.Id || doc.GetString("memo") != row["entry_no"] || doc.GetInt64("amount_cents") != 9650 || d.GetInt64("amount_cents") != j.GetInt64("credit_cents")-j.GetInt64("debit_cents") {
			t.Fatal("changed deposit or journal mapping")
		}
	}
	if actionCount(t, f, "journal_entries") != 2 || actionCount(t, f, "deposits") != 2 || find("accounts", "public_id", 3001).GetInt64("balance_cents") != bank.GetInt64("balance_cents") {
		t.Fatal("reposted deposit or changed balance")
	}
	doc := find("deposits", "memo", "JE-007506")
	locked := proposedToken(t, f.call(UnifiedPath, key, tool, map[string]any{"deposit_id": publicID(doc), "lines": []map[string]any{{"line_number": 1, "memo": "Late edit"}}}))
	f.company.Set("lock_date", "2026-01-06")
	if err := f.app.Save(f.company); err != nil {
		t.Fatal(err)
	}
	assertActionError(t, confirm(locked), "locked")

}

func TestMixedMemoEdits(t *testing.T) {
	f, key := bankFixture(t)
	const date = "2026-01-06"
	const tool = "propose-edit-memo-tool"
	call := func(name string, args map[string]any) toolResult { return f.call(UnifiedPath, key, name, args) }
	commit := func(name string, args map[string]any) {
		t.Helper()
		token := proposedToken(t, call(name, args))
		if r := call("confirm-proposal-tool", map[string]any{"token": token}); r.IsError {
			t.Fatal(r.Content[0].Text)
		}
	}
	find := func(table, field string, value any) *core.Record {
		t.Helper()
		r, err := f.app.FindFirstRecordByData(table, field, value)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	commit("propose-check-tool", map[string]any{"date": date, "payee": "Vendor", "check_number": "1001", "bank_account_id": 3001, "lines": []map[string]any{{"account_id": 3003, "amount": 50}, {"account_id": 3002, "amount": -10}}})
	commit("propose-transfer-tool", map[string]any{"date": date, "from_account_id": 3001, "to_account_id": 3010, "amount": 30, "memo": "Old transfer"})
	commit("propose-journal-entry-tool", map[string]any{"entry_date": date, "memo": "Manual", "lines": []map[string]any{{"account_id": 3003, "debit": 5}, {"account_id": 3001, "credit": 5}}})
	check := find("cheques", "cheque_no", "1001")
	transfer := find("transfers", "memo", "Old transfer")
	manual := find("journal_entries", "memo", "Manual")
	linked := func(doc *core.Record) string {
		t.Helper()
		je := find("journal_entries", "id", doc.GetString("journal_entry"))
		if je.GetString("source_kind") == "" {
			t.Fatal("missing source link")
		}
		no := je.GetString("entry_no")
		r := call("propose-delete-journal-entry-tool", map[string]any{"entry_no": no})
		assertActionError(t, r, "belongs to")
		if strings.Contains(r.Content[0].Text, "cleared") {
			t.Fatal("source link reported as cleared")
		}
		return no
	}
	chNo, trNo := linked(check), linked(transfer)
	rows, err := f.app.FindRecordsByFilter("journal_lines", "is_posted = true", "", 0, 0)
	if err != nil || len(rows) != 7 {
		t.Fatalf("postings %d %v", len(rows), err)
	}
	for _, r := range rows {
		if r.GetString("cleared_at") != "" || r.GetString("bank_reconciliation") != "" {
			t.Fatal("fresh MCP posting was cleared or reconciled")
		}
	}
	batch := map[string]any{"lines": []map[string]any{
		{"entry_no": chNo, "account_id": 3002, "memo": "Vendor credit"},
		{"entry_no": trNo, "memo": "Fund operations"},
		{"entry_no": manual.GetString("entry_no"), "line_number": 1, "memo": "Office supplies"},
	}}
	checkOnly := f.credential(2, []string{"cheques:write"}, time.Time{}, time.Time{})
	assertActionError(t, f.call(UnifiedPath, checkOnly, tool, batch), "does not have permission")
	commit(tool, batch)
	if find("cheque_lines", "description", "Vendor credit").GetInt64("amount_cents") != -1000 || find("journal_lines", "memo", "Vendor credit").GetInt64("credit_cents") != 1000 {
		t.Fatal("incorrect check credit")
	}
	if find("journal_lines", "memo", "Office supplies").GetString("journal_entry") != manual.Id {
		t.Fatal("wrong manual entry")
	}
	if find("transfers", "id", transfer.Id).GetString("memo") != "Fund operations" {
		t.Fatal("transfer header")
	}
	for _, r := range rows {
		after := find("journal_lines", "id", r.Id)
		if after.GetString("journal_entry") == transfer.GetString("journal_entry") && !strings.Contains(after.GetString("memo"), "Fund operations") {
			t.Fatal("transfer leg")
		}
		for _, field := range []string{"account", "debit_cents", "credit_cents", "journal_entry", "entry_date", "cleared_at", "bank_reconciliation"} {
			if r.GetString(field) != after.GetString(field) {
				t.Fatalf("%s changed", field)
			}
		}
	}
	commit(tool, map[string]any{"transfer_id": publicID(transfer), "lines": []map[string]any{{"account_id": 3010, "memo": "Destination only"}}})
	commit(tool, map[string]any{"entry_id": publicID(manual), "memo": "Corrected header"})
	if find("journal_entries", "id", manual.Id).GetString("memo") != "Corrected header" || find("journal_lines", "memo", "Destination only").GetString("account") != find("accounts", "public_id", 3010).Id {
		t.Fatal("incorrect header or leg")
	}
	if actionCount(t, f, "journal_entries") != 3 || actionCount(t, f, "journal_lines") != 7 {
		t.Fatal("unexpected repost")
	}
	line := find("journal_lines", "memo", "Office supplies")
	line.Set("cleared_at", time.Now().UTC())
	if err := f.app.Save(line); err != nil {
		t.Fatal(err)
	}
	assertActionError(t, call(tool, map[string]any{"entry_id": publicID(manual), "memo": "Blocked"}), "marked cleared")
}
