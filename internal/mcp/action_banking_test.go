package mcp

import (
	"errors"
	"maps"
	"strconv"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func bankFixture(t *testing.T) (*testMCP, string) {
	t.Helper()
	t.Setenv("MCP_WRITE_ENABLED", "true")
	f := newTestMCP(t)
	setCompanyWrites(t, f, true)
	actionAccounts(f, f.company.Id, 3001)
	f.save("accounts", map[string]any{"company": f.company.Id, "public_id": 3010, "code": "1010", "name": "CHK 4740", "type": "asset", "subtype": "bank", "normal_balance": "debit", "is_active": true})
	f.save("accounts", map[string]any{"company": f.company.Id, "public_id": 3011, "code": "2100", "name": "Visa", "type": "liability", "subtype": "credit_card", "normal_balance": "credit", "is_active": true})
	return f, f.credential(1, []string{"*"}, time.Time{}, time.Time{})
}

func TestBankingProposals(t *testing.T) {
	f, key := bankFixture(t)
	for _, tc := range []struct {
		tool, collection string
		args             map[string]any
	}{
		{"deposit", "deposits", map[string]any{"bank_account_id": 3001, "source_account_id": 3002}},
		{"check", "cheques", map[string]any{"bank_account_id": 3001, "expense_account_id": 3003, "payee": "Stationery", "check_number": "1001"}},
		{"transfer", "transfers", map[string]any{"from_account_id": 3001, "to_account": "CHK 4740"}},
		{"card-payment", "transfers", map[string]any{"bank_account_id": 3001, "card_account_id": 3011}},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			tc.args["amount_cents"] = 1250
			tc.args["date"] = "2026-01-21"
			before := actionCount(t, f, tc.collection)
			token := proposedToken(t, f.call(UnifiedPath, key, "propose-"+tc.tool+"-tool", tc.args))
			if actionCount(t, f, tc.collection) != before {
				t.Fatal("proposal wrote a transaction")
			}
			for range 2 {
				r := f.call(UnifiedPath, key, "confirm-proposal-tool", map[string]any{"token": token})
				if r.IsError || actionCount(t, f, tc.collection) != before+1 {
					t.Fatal(r.Content[0].Text)
				}
			}
		})
	}
	if n := actionCount(t, f, "journal_entries"); n != 4 {
		t.Fatalf("posted %d journals", n)
	}
	assertActionError(t, f.call(ActionsPath, key, "propose-card-payment-tool", map[string]any{"date": "2026-01-21", "bank_account_id": 3001, "card_account_id": 3010, "amount": 5}), "Invalid account type")
}

func TestJournalChanges(t *testing.T) {
	for _, scenario := range []string{"delete draft", "void", "convert", "convert draft", "rollback", "stale"} {
		t.Run(scenario, func(t *testing.T) {
			f, key := bankFixture(t)
			posted := scenario != "delete draft" && scenario != "convert draft"
			token := proposedToken(t, f.call(ActionsPath, key, "propose-journal-entry-tool", map[string]any{"entry_date": "2026-01-21", "post": posted, "lines": []map[string]any{{"account_id": 3002, "credit": 15}, {"account_id": 3001, "debit": 15}}}))
			confirm := func(token string) toolResult {
				return f.call(ActionsPath, key, "confirm-proposal-tool", map[string]any{"token": token})
			}
			if r := confirm(token); r.IsError {
				t.Fatal(r.Content[0].Text)
			}
			entry, err := f.app.FindFirstRecordByFilter("journal_entries", "public_id > 0")
			if err != nil {
				t.Fatal(err)
			}
			tool := "propose-convert-journal-entry-tool"
			args := map[string]any{"entry_no": entry.GetString("entry_no"), "target_type": "deposit"}
			if scenario == "void" || scenario == "delete draft" {
				tool = "propose-delete-journal-entry-tool"
				args = map[string]any{"entry_id": publicID(entry)}
			}
			if scenario == "convert" {
				limited := f.credential(2, []string{"journal-entries:write"}, time.Time{}, time.Time{})
				assertActionError(t, f.call(ActionsPath, limited, tool, args), "permitted banking target")
			}
			token = proposedToken(t, f.call(ActionsPath, key, tool, args))
			if scenario == "rollback" {
				f.app.OnRecordCreate("deposits").BindFunc(func(e *core.RecordEvent) error { return errors.New("injected failure") })
			}
			if scenario == "stale" {
				entry.Set("revision", entry.GetInt("revision")+1)
				if err := f.app.Save(entry); err != nil {
					t.Fatal(err)
				}
			}
			r := confirm(token)
			n := actionCount(t, f, "journal_entries")
			d := actionCount(t, f, "deposits")
			if scenario == "rollback" || scenario == "stale" {
				original, err := f.app.FindRecordById("journal_entries", entry.Id)
				if !r.IsError || n != 1 || d != 0 || err != nil || original.GetString("voided_at") != "" {
					t.Fatal("failed change modified journal")
				}
				return
			}
			if r.IsError {
				t.Fatal(r.Content[0].Text)
			}
			if repeat := confirm(token); repeat.IsError || repeat.Content[0].Text != r.Content[0].Text {
				t.Fatal("confirmation not idempotent")
			}
			if scenario == "delete draft" && n != 0 || scenario == "void" && n != 2 || scenario == "convert" && (n != 3 || d != 1) || scenario == "convert draft" && (n != 0 || d != 1) {
				t.Fatalf("journals %d deposits %d", n, d)
			}
			if posted {
				orig, err := f.app.FindRecordById("journal_entries", entry.Id)
				if err != nil || orig.GetString("voided_at") == "" {
					t.Fatal("missing void")
				}
				reversal, err := f.app.FindRecordById("journal_entries", orig.GetString("reversed_by_entry"))
				if err != nil || reversal.GetString("entry_date") != "2026-01-21" {
					t.Fatal("wrong reversal date")
				}
			}
		})
	}
}

func TestConversionPreservesBalances(t *testing.T) {
	f, key := bankFixture(t)
	confirm := func(t *testing.T, token string) {
		t.Helper()
		if r := f.call(ActionsPath, key, "confirm-proposal-tool", map[string]any{"token": token}); r.IsError {
			t.Fatal(r.Content[0].Text)
		}
	}
	balances := func(t *testing.T) map[int64]int64 {
		t.Helper()
		rows, err := f.app.FindRecordsByFilter("accounts", "is_active = true", "", 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		out := map[int64]int64{}
		for _, row := range rows {
			out[publicID(row)] = row.GetInt64("balance_cents")
		}
		return out
	}
	for _, tc := range []struct {
		target        string
		debit, credit int
	}{
		{"check", 3003, 3001}, {"transfer", 3010, 3001}, {"card_payment", 3011, 3001}, {"deposit", 3001, 3002},
	} {
		t.Run(tc.target, func(t *testing.T) {
			confirm(t, proposedToken(t, f.call(ActionsPath, key, "propose-journal-entry-tool", map[string]any{
				"entry_date": "2026-01-21", "memo": "convert " + tc.target,
				"lines": []map[string]any{{"account_id": tc.debit, "debit_cents": 1834}, {"account_id": tc.credit, "credit_cents": 1834}},
			})))
			entry, err := f.app.FindFirstRecordByData("journal_entries", "memo", "convert "+tc.target)
			if err != nil {
				t.Fatal(err)
			}
			args := map[string]any{"entry_id": publicID(entry), "target_type": tc.target}
			if tc.target == "check" {
				args["payee"] = "Office Supplies"
				assertActionError(t, f.call(ActionsPath, key, "propose-convert-journal-entry-tool", args), "check number")
				args["check_number"] = "1042"
			}
			before := balances(t)
			confirm(t, proposedToken(t, f.call(ActionsPath, key, "propose-convert-journal-entry-tool", args)))
			if after := balances(t); !maps.Equal(before, after) {
				t.Fatalf("balances changed from %v to %v", before, after)
			}
			assertActionError(t, f.call(ActionsPath, key, "propose-delete-journal-entry-tool", map[string]any{"entry_id": publicID(entry)}), "unavailable")
		})
	}
}

func TestTransferRequiresExistingAccounts(t *testing.T) {
	f, key := bankFixture(t)
	// Neither a partial name nor a coincidental public ID is an account code.
	f.save("accounts", map[string]any{"company": f.company.Id, "public_id": 4770, "code": "1020", "name": "Reserve 47701", "type": "asset", "subtype": "bank", "normal_balance": "debit", "is_active": true})
	dest := f.save("accounts", map[string]any{"company": f.company.Id, "public_id": 3012, "code": "1030", "name": "1010", "type": "asset", "subtype": "bank", "normal_balance": "debit", "is_active": true})
	propose := func(args map[string]any) toolResult {
		args["date"] = "2026-01-21"
		args["amount"] = 10
		return f.call(UnifiedPath, key, "propose-transfer-tool", args)
	}
	for _, args := range []map[string]any{
		{"from_account_id": 3001, "to_account": "4770"},
		{"from_account": "4770", "to_account_id": 3010},
		{"from_account_id": 3001, "to_account": "CHK 4770"},
		{"from_account_id": 3001, "to_account": "CHK"},
		{"from_account_id": 3001, "to_account": "1010"},
		{"from_account_id": 3001, "to_account_id": 9999},
		{"from_account_id": 3001, "to_account": "CHK 4740", "to_account_id": 4770},
		{"from_account_id": 3001, "to_account": "1000"},
		{"from_account_id": 3001, "to_account_id": 3002},
	} {
		if r := propose(args); !r.IsError {
			t.Fatalf("accepted invalid transfer %v", args)
		}
	}
	if actionCount(t, f, proposalsCollection) != 0 {
		t.Fatal("invalid transfer created a proposal")
	}
	token := proposedToken(t, propose(map[string]any{"from_account": "1000", "to_account": "1030"}))
	dest.Set("is_active", false)
	if err := f.app.Save(dest); err != nil {
		t.Fatal(err)
	}
	assertActionError(t, f.call(UnifiedPath, key, "confirm-proposal-tool", map[string]any{"token": token}), "active")
	if actionCount(t, f, "transfers") != 0 {
		t.Fatal("transfer committed with inactive account")
	}
}

func TestSplitBanking(t *testing.T) {
	f, key := bankFixture(t)
	f.save("accounts", map[string]any{"company": f.company.Id, "public_id": 3012, "code": "2110", "name": "Mastercard", "type": "liability", "subtype": "credit_card", "normal_balance": "credit", "is_active": true})
	f.save("accounts", map[string]any{"company": f.company.Id, "public_id": 3013, "code": "405", "name": "Services", "type": "income", "subtype": "income", "normal_balance": "credit", "is_active": true})
	propose := func(kind string, args map[string]any) toolResult {
		args["date"] = "2026-01-06"
		return f.call(UnifiedPath, key, "propose-"+kind+"-tool", args)
	}
	confirm := func(r toolResult) {
		t.Helper()
		token := proposedToken(t, r)
		for range 2 {
			res := f.call(UnifiedPath, key, "confirm-proposal-tool", map[string]any{"token": token})
			if res.IsError {
				t.Fatal(res.Content[0].Text)
			}
		}
	}
	rows := []map[string]any{{"account_id": 3002, "amount": 100}, {"account_id": 3003, "amount": -3.50, "description": "Stripe fee"}}
	args := map[string]any{"bank_account_id": 3001, "lines": rows, "amount": 96.50}
	r := propose("deposit", args)
	for _, part := range []string{"Debit: 1000", "96.50", "Debit: 5000", "3.50", "Credit: 4000", "100.00", "Stripe fee"} {
		if !strings.Contains(r.Content[0].Text, part) {
			t.Fatal(r.Content[0].Text)
		}
	}
	confirm(r)
	assertCount := func(table, filter string, want int) {
		t.Helper()
		matches, err := f.app.FindRecordsByFilter(table, filter, "", 0, 0)
		if err != nil || len(matches) != want {
			t.Fatalf("%s %s: got %d, want %d (%v)", table, filter, len(matches), want, err)
		}
	}
	assertCount("deposits", "amount_cents = 9650", 1)
	assertCount("deposit_lines", "amount_cents = -350", 1)
	assertCount("journal_lines", "debit_cents = 350", 1)
	assertCount("journal_lines", "debit_cents = 9650", 1)
	assertCount("journal_lines", "credit_cents = 10000", 1)
	args["amount"] = 100
	assertActionError(t, propose("deposit", args), "net sum")
	delete(args, "amount")
	rows[0]["amount"] = 60
	args["lines"] = append(rows, map[string]any{"account": "405", "amount_cents": 4000})
	confirm(propose("deposit", args))
	assertCount("deposits", "amount_cents = 9650", 2)
	confirm(propose("check", map[string]any{"bank_account_id": 3001, "payee": "Office", "check_number": "123", "lines": []map[string]any{{"account_id": 3003, "amount": 20}, {"account_id": 3003, "amount": 5}}}))
	assertCount("cheques", "amount_cents = 2500", 1)
	assertCount("cheque_lines", "amount_cents > 0", 2)
	confirm(propose("card-payment", map[string]any{"bank_account_id": 3001, "lines": []map[string]any{{"account_id": 3011, "amount": 40}, {"account_id": 3012, "amount": 80}}}))
	assertCount("transfers", "status = 'posted'", 2)
	confirm(propose("journal-entry", map[string]any{"entry_date": "2026-01-06", "memo": "Payout", "lines": []map[string]any{{"account_id": 3001, "debit": 96.5}, {"account_id": 3003, "debit": 3.5, "memo": "Processing"}, {"account_id": 3002, "credit": 100}}}))
	entry, err := f.app.FindFirstRecordByData("journal_entries", "memo", "Payout")
	if err != nil {
		t.Fatal(err)
	}
	confirm(propose("convert-journal-entry", map[string]any{"entry_id": publicID(entry), "target_type": "deposit"}))
	assertCount("deposit_lines", "amount_cents = -350 && description = 'Processing'", 1)
}

func TestBankingClass(t *testing.T) {
	f, key := bankFixture(t)
	other := f.save("companies", map[string]any{
		"name": "Other Books", "slug": "other", "active": true,
		"setup_completed_at": time.Now().UTC(), "currency_code": "USD", "fiscal_year_start_month": 1,
	})
	west := f.save("classifications", map[string]any{"company": f.company.Id, "public_id": 51, "name": "West", "is_active": true})
	east := f.save("classifications", map[string]any{"company": f.company.Id, "public_id": 52, "name": "East", "is_active": true})
	f.save("classifications", map[string]any{"company": f.company.Id, "public_id": 53, "name": "Retired", "is_active": false})
	f.save("classifications", map[string]any{"company": other.Id, "public_id": 90, "name": "Foreign", "is_active": true})
	propose := func(kind string, args map[string]any) toolResult {
		full := map[string]any{"date": "2026-01-06", "bank_account_id": 3001}
		if kind == "check" {
			full["payee"], full["check_number"] = "Office", "77"
		}
		maps.Copy(full, args)
		return f.call(UnifiedPath, key, "propose-"+kind+"-tool", full)
	}
	confirm := func(token string) toolResult {
		return f.call(UnifiedPath, key, "confirm-proposal-tool", map[string]any{"token": token})
	}
	// Only the offset lines hold a class, on the document and in its journal.
	for name, tc := range map[string]struct {
		kind    string
		args    map[string]any
		preview string
		want    map[string]string
	}{
		"deposit":       {"deposit", map[string]any{"source_account_id": 3002, "amount_cents": 700, "class": "West"}, "Class: West (ID 51)", map[string]string{"700": west.Id}},
		"check":         {"check", map[string]any{"expense_account_id": 3003, "amount_cents": 700, "class_id": 52}, "Class: East (ID 52)", map[string]string{"700": east.Id}},
		"blank class":   {"deposit", map[string]any{"source_account_id": 3002, "amount_cents": 700, "class": "", "class_id": nil}, "Credit: 4000", map[string]string{"700": ""}},
		"split deposit": {"deposit", map[string]any{"lines": []map[string]any{{"account_id": 3002, "amount_cents": 900, "class": "West"}, {"account_id": 3003, "amount_cents": -200}}}, "Class: West (ID 51)", map[string]string{"900": west.Id, "-200": ""}},
		"shared class":  {"check", map[string]any{"class": "West", "lines": []map[string]any{{"account_id": 3003, "amount_cents": 900}, {"account_id": 3003, "amount_cents": 200, "class_id": 52}}}, "Class: East (ID 52)", map[string]string{"900": west.Id, "200": east.Id}},
	} {
		t.Run(name, func(t *testing.T) {
			f.t = t
			tc.args["check_number"] = name
			tc.args["memo"] = name
			r := propose(tc.kind, tc.args)
			token := proposedToken(t, r)
			if !strings.Contains(r.Content[0].Text, tc.preview) {
				t.Fatal(r.Content[0].Text)
			}
			if r := confirm(token); r.IsError {
				t.Fatal(r.Content[0].Text)
			}
			table := map[string]string{"deposit": "deposit", "check": "cheque"}[tc.kind]
			doc, err := f.app.FindFirstRecordByData(table+"s", "memo", name)
			if err != nil {
				t.Fatal(err)
			}
			lines, err := f.app.FindRecordsByFilter(table+"_lines", table+" = '"+doc.Id+"'", "", 0, 0)
			if err != nil || len(lines) != len(tc.want) {
				t.Fatalf("%d lines (%v)", len(lines), err)
			}
			for _, line := range lines {
				if got, want := line.GetString("class"), tc.want[line.GetString("amount_cents")]; got != want {
					t.Errorf("line %s class = %q, want %q", line.GetString("amount_cents"), got, want)
				}
			}
			posted, err := f.app.FindRecordsByFilter("journal_lines", "journal_entry = '"+doc.GetString("journal_entry")+"'", "", 0, 0)
			if err != nil || len(posted) != len(tc.want)+1 {
				t.Fatalf("%d journal lines (%v)", len(posted), err)
			}
			for _, line := range posted {
				amount := line.GetInt("debit_cents") - line.GetInt("credit_cents")
				if tc.kind == "deposit" {
					amount = -amount
				}
				if got, want := line.GetString("class"), tc.want[strconv.Itoa(amount)]; got != want {
					t.Errorf("journal line %d class = %q, want %q", amount, got, want)
				}
			}
		})
	}
	f.t = t

	before := actionCount(t, f, proposalsCollection)
	for want, class := range map[string]map[string]any{
		"must be active":    {"class": "Retired"},
		"No matching class": {"class": "Wes"},
		"exact name":        {"class_id": 90},
		"not both":          {"class": "West", "class_id": 51},
		"numeric API ID":    {"class_id": "West"},
	} {
		args := map[string]any{"source_account_id": 3002, "amount": 5}
		maps.Copy(args, class)
		assertActionError(t, propose("deposit", args), want)
	}
	assertActionError(t, propose("deposit", map[string]any{"lines": []map[string]any{{"account_id": 3002, "amount": 5, "class": "Nope"}}}), "Line 1: No matching class")
	assertActionError(t, propose("card-payment", map[string]any{"card_account_id": 3011, "amount": 5, "class": "West"}), "Only deposits and checks")
	assertActionError(t, propose("card-payment", map[string]any{"lines": []map[string]any{{"account_id": 3011, "amount": 5, "class": "West"}}}), "Only deposits and checks")
	if actionCount(t, f, proposalsCollection) != before {
		t.Fatal("a refused class created a proposal")
	}

	// A class retired between the proposal and its confirmation blocks it.
	token := proposedToken(t, propose("deposit", map[string]any{"source_account_id": 3002, "amount": 5, "class": "West"}))
	deposits := actionCount(t, f, "deposits")
	west.Set("is_active", false)
	if err := f.app.Save(west); err != nil {
		t.Fatal(err)
	}
	assertActionError(t, confirm(token), "must be active")
	if actionCount(t, f, "deposits") != deposits {
		t.Fatal("deposit committed with an inactive class")
	}
}

func TestCardSplitRollback(t *testing.T) {
	f, key := bankFixture(t)
	args := map[string]any{"date": "2026-01-06", "bank_account_id": 3001, "lines": []map[string]any{{"account_id": 3011, "amount": 40}, {"account_id": 3011, "amount": 80}}}
	token := proposedToken(t, f.call(UnifiedPath, key, "propose-card-payment-tool", args))
	attempts := 0
	f.app.OnRecordCreate("transfers").BindFunc(func(e *core.RecordEvent) error {
		attempts++
		if attempts == 2 {
			return errors.New("second transfer failed")
		}
		return e.Next()
	})
	r := f.call(UnifiedPath, key, "confirm-proposal-tool", map[string]any{"token": token})
	if attempts != 2 || !r.IsError || actionCount(t, f, "transfers") != 0 || actionCount(t, f, "journal_entries") != 0 {
		t.Fatal("failed card payment left a partial transfer")
	}
}
