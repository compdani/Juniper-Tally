package mcp

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func TestSetClass(t *testing.T) {
	f, key := bankFixture(t)
	const date, tool = "2026-01-06", "propose-set-class-tool"
	west := f.save("classifications", map[string]any{"company": f.company.Id, "public_id": 51, "name": "West", "is_active": true})
	east := f.save("classifications", map[string]any{"company": f.company.Id, "public_id": 52, "name": "East", "is_active": true})
	call := func(name string, args map[string]any) toolResult { return f.call(UnifiedPath, key, name, args) }
	confirm := func(token string) toolResult {
		return call("confirm-proposal-tool", map[string]any{"token": token})
	}
	commit := func(name string, args map[string]any) string {
		t.Helper()
		r := call(name, args)
		token := proposedToken(t, r)
		for range 2 {
			if r := confirm(token); r.IsError {
				t.Fatal(r.Content[0].Text)
			}
		}
		return r.Content[0].Text
	}
	find := func(table, field string, value any) *core.Record {
		t.Helper()
		r, err := f.app.FindFirstRecordByData(table, field, value)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	commit("propose-deposit-tool", map[string]any{"date": date, "bank_account_id": 3001, "memo": "Payout", "lines": []map[string]any{
		{"account_id": 3002, "amount": 50}, {"account_id": 3002, "amount": 50}, {"account_id": 3003, "amount": -3.50},
	}})
	commit("propose-check-tool", map[string]any{"date": date, "bank_account_id": 3001, "payee": "Vendor", "check_number": "1001", "lines": []map[string]any{
		{"account_id": 3003, "amount": 50}, {"account_id": 3002, "amount": -10, "class": "East"},
	}})
	commit("propose-transfer-tool", map[string]any{"date": date, "from_account_id": 3001, "to_account_id": 3010, "amount": 30, "memo": "Move"})
	deposit, check := find("deposits", "memo", "Payout"), find("cheques", "cheque_no", "1001")
	entryNo := func(doc *core.Record) string {
		return find("journal_entries", "id", doc.GetString("journal_entry")).GetString("entry_no")
	}
	depositNo, checkNo := entryNo(deposit), entryNo(check)

	// want lists the class of each source line. Its journal line must match,
	// and the bank line never has one.
	verify := func(step string, doc *core.Record, want ...string) {
		t.Helper()
		kind := strings.TrimSuffix(doc.Collection().Name, "s")
		lines, err := f.app.FindRecordsByFilter(kind+"_lines", kind+" = {:doc}", "line_order", 0, 0, dbx.Params{"doc": doc.Id})
		if err != nil {
			t.Fatal(err)
		}
		posted, err := f.app.FindRecordsByFilter("journal_lines", "journal_entry = {:je}", "", 0, 0, dbx.Params{"je": doc.GetString("journal_entry")})
		if err != nil {
			t.Fatal(err)
		}
		sign, expected, actual, got := 1, []string{}, []string{}, []string{}
		if kind == "deposit" {
			sign = -1
		}
		for _, line := range lines {
			got = append(got, line.GetString("class"))
			expected = append(expected, line.GetString("account")+line.GetString("class")+strconv.Itoa(sign*line.GetInt("amount_cents")))
		}
		for _, line := range posted {
			if line.GetString("account") == doc.GetString("bank_account") {
				if line.GetString("class") != "" {
					t.Errorf("%s: the bank line has a class", step)
				}
				continue
			}
			actual = append(actual, line.GetString("account")+line.GetString("class")+strconv.Itoa(line.GetInt("debit_cents")-line.GetInt("credit_cents")))
		}
		slices.Sort(expected)
		slices.Sort(actual)
		if !slices.Equal(got, want) || !slices.Equal(expected, actual) {
			t.Errorf("%s: classes %q, want %q; journal %q, want %q", step, got, want, actual, expected)
		}
	}
	entries, bank := actionCount(t, f, "journal_entries"), find("accounts", "public_id", 3001).GetInt64("balance_cents")

	preview := commit(tool, map[string]any{"deposit_id": publicID(deposit), "class": "West"})
	if !strings.Contains(preview, "no class → West (ID 51)") {
		t.Fatal(preview)
	}
	verify("whole deposit", deposit, west.Id, west.Id, west.Id)
	assertActionError(t, call(tool, map[string]any{"entry_no": depositNo, "class_id": 51}), "already has the requested classes")

	commit(tool, map[string]any{"deposit_id": publicID(deposit), "lines": []map[string]any{{"line_number": 2, "class_id": 52}, {"account": "5000", "clear_class": true}}})
	verify("two lines", deposit, west.Id, east.Id, "")

	stale := proposedToken(t, call(tool, map[string]any{"check_id": publicID(check), "clear_class": true}))
	batch := map[string]any{"class": "West", "lines": []map[string]any{{"entry_no": depositNo}, {"entry_no": checkNo, "account_id": 3003}}}
	token := proposedToken(t, call(tool, batch))
	hook := f.app.OnRecordUpdate("cheque_lines")
	id := hook.BindFunc(func(*core.RecordEvent) error { return errors.New("forced failure") })
	if !confirm(token).IsError {
		t.Fatal("expected a failed batch")
	}
	hook.Unbind(id)
	verify("rolled back deposit", deposit, west.Id, east.Id, "")
	verify("rolled back check", check, "", east.Id)
	if r := confirm(token); r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	verify("batch deposit", deposit, west.Id, west.Id, west.Id)
	verify("batch check", check, west.Id, east.Id)
	assertActionError(t, confirm(stale), "changed")

	// Deposits saved by older versions kept the class off the journal.
	line, err := f.app.FindFirstRecordByFilter("journal_lines", "journal_entry = {:je} && debit_cents = 350", dbx.Params{"je": deposit.GetString("journal_entry")})
	if err != nil {
		t.Fatal(err)
	}
	line.Set("class", "")
	if err := f.app.Save(line); err != nil {
		t.Fatal(err)
	}
	if preview := commit(tool, map[string]any{"deposit_id": publicID(deposit), "class": "West"}); !strings.Contains(preview, "(journal: no class) → West") || strings.Count(preview, "(unchanged)") != 2 {
		t.Fatal(preview)
	}
	verify("journal repaired", deposit, west.Id, west.Id, west.Id)

	if actionCount(t, f, "journal_entries") != entries || find("accounts", "public_id", 3001).GetInt64("balance_cents") != bank {
		t.Fatal("a class change reposted or moved a balance")
	}

	for name, tc := range map[string]struct {
		args map[string]any
		want string
	}{
		"no class":     {map[string]any{"deposit_id": publicID(deposit)}, "Provide class"},
		"both":         {map[string]any{"deposit_id": publicID(deposit), "class": "East", "clear_class": true}, "either a class or clear_class"},
		"unknown":      {map[string]any{"deposit_id": publicID(deposit), "class": "Eas"}, "No matching class"},
		"other field":  {map[string]any{"deposit_id": publicID(deposit), "class": "East", "lines": []map[string]any{{"line_number": 1, "amount": 5}}}, "Only the class"},
		"line twice":   {map[string]any{"deposit_id": publicID(deposit), "class": "East", "lines": []map[string]any{{"line_number": 1}, {"line_number": 1}}}, "only be edited once"},
		"transfer":     {map[string]any{"entry_no": entryNo(find("transfers", "memo", "Move")), "class": "East"}, "Only deposits and checks"},
		"no selection": {map[string]any{"class": "East"}, "Provide one transaction"},
	} {
		if r := call(tool, tc.args); !r.IsError || !strings.Contains(r.Content[0].Text, tc.want) {
			t.Errorf("%s: %s", name, r.Content[0].Text)
		}
	}
	depositsOnly := f.credential(2, []string{"deposits:write"}, time.Time{}, time.Time{})
	assertActionError(t, f.call(UnifiedPath, depositsOnly, tool, map[string]any{"check_id": publicID(check), "class": "West"}), "does not have permission")

	inactive := proposedToken(t, call(tool, map[string]any{"deposit_id": publicID(deposit), "class": "East"}))
	east.Set("is_active", false)
	if err := f.app.Save(east); err != nil {
		t.Fatal(err)
	}
	assertActionError(t, confirm(inactive), "must be active")
	locked := proposedToken(t, call(tool, map[string]any{"deposit_id": publicID(deposit), "clear_class": true}))
	f.company.Set("lock_date", date)
	if err := f.app.Save(f.company); err != nil {
		t.Fatal(err)
	}
	assertActionError(t, confirm(locked), "locked")
	verify("refused changes", deposit, west.Id, west.Id, west.Id)
}

func TestSetClassSkipsReceiptLines(t *testing.T) {
	f, key := bankFixture(t)
	west := f.save("classifications", map[string]any{"company": f.company.Id, "public_id": 51, "name": "West", "is_active": true})
	args := map[string]any{"date": "2026-01-06", "bank_account_id": 3001, "lines": []map[string]any{{"account_id": 3002, "amount": 50}, {"account_id": 3003, "amount": 20}}}
	token := proposedToken(t, f.call(UnifiedPath, key, "propose-deposit-tool", args))
	if r := f.call(UnifiedPath, key, "confirm-proposal-tool", map[string]any{"token": token}); r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	bank, err := f.app.FindFirstRecordByData("accounts", "public_id", 3001)
	if err != nil {
		t.Fatal(err)
	}
	customer := f.save("contacts", map[string]any{"company": f.company.Id, "public_id": 71, "display_name": "Customer", "is_customer": true, "is_active": true})
	receipt := f.save("customer_receipts", map[string]any{"contact": customer.Id, "deposit_to_account": bank.Id, "company": f.company.Id, "public_id": 61, "receipt_no": "R-61", "receipt_date": "2026-01-06", "amount_cents": 2000, "status": "posted"})
	line, err := f.app.FindFirstRecordByData("deposit_lines", "amount_cents", 2000)
	if err != nil {
		t.Fatal(err)
	}
	line.Set("customer_receipt", receipt.Id)
	if err := f.app.Save(line); err != nil {
		t.Fatal(err)
	}
	deposit, err := f.app.FindRecordById("deposits", line.GetString("deposit"))
	if err != nil {
		t.Fatal(err)
	}
	propose := func(extra map[string]any) toolResult {
		extra["deposit_id"], extra["class"] = publicID(deposit), "West"
		return f.call(UnifiedPath, key, "propose-set-class-tool", extra)
	}
	assertActionError(t, propose(map[string]any{"lines": []map[string]any{{"line_number": 2}}}), "excluding bank and receipt lines")
	r := propose(map[string]any{})
	if !strings.Contains(r.Content[0].Text, "Receipt lines can't have a class") {
		t.Fatal(r.Content[0].Text)
	}
	if r := f.call(UnifiedPath, key, "confirm-proposal-tool", map[string]any{"token": proposedToken(t, r)}); r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	tagged, err := f.app.FindRecordsByFilter("deposit_lines", "class = {:class}", "", 0, 0, dbx.Params{"class": west.Id})
	if err != nil || len(tagged) != 1 || tagged[0].GetInt("amount_cents") != 5000 {
		t.Fatalf("tagged lines = %d (%v)", len(tagged), err)
	}
}
