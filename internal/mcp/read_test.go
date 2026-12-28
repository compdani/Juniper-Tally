package mcp

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/apiv1"
)

func (f *testMCP) call(path, key, name string, args map[string]any) toolResult {
	f.t.Helper()
	payload, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 10, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args},
	})
	if err != nil {
		f.t.Fatal(err)
	}
	w := f.request(http.MethodPost, path, key, string(payload), nil, http.StatusOK)
	var reply struct{ Result toolResult }
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil || len(reply.Result.Content) != 1 ||
		reply.Result.Content[0].Type != "text" {
		f.t.Fatalf("unexpected tool response: %s", w.Body.String())
	}
	return reply.Result
}

func TestReadToolCatalogScopeAndTenantIsolation(t *testing.T) {
	f := newTestMCP(t)
	key := f.credential(1, []string{"*"}, time.Time{}, time.Time{})
	limited := f.credential(2, []string{"banking:read"}, time.Time{}, time.Time{})
	foreign := f.save("companies", map[string]any{
		"name": "Foreign Secret Books", "slug": "foreign", "active": true,
		"setup_completed_at": time.Now().UTC(), "currency_code": "USD", "fiscal_year_start_month": 1,
	})
	for _, seed := range []struct {
		company, label string
		id             int
		deleted        time.Time
	}{
		{f.company.Id, "Local Reference", 3001, time.Time{}},
		{f.company.Id, "Deleted Local", 3002, time.Now()},
		{foreign.Id, "Foreign Secret", 3003, time.Time{}},
	} {
		f.save("accounts", map[string]any{
			"company": seed.company, "public_id": seed.id, "name": seed.label + " Bank", "code": "100" + string(rune('0'+seed.id-3000)),
			"type": "asset", "subtype": "bank", "normal_balance": "debit", "is_active": true, "deleted_at": seed.deleted,
		})
		f.save("contacts", map[string]any{
			"company": seed.company, "public_id": seed.id, "display_name": seed.label + " Contact",
			"is_vendor": true, "is_customer": true, "is_active": true, "deleted_at": seed.deleted,
		})
		f.save("items", map[string]any{
			"company": seed.company, "public_id": seed.id, "name": seed.label + " Item", "type": "inventory",
			"track_inventory": true, "is_active": true, "qty_on_hand": "7", "deleted_at": seed.deleted,
		})
	}
	foreignRevenue := f.save("accounts", map[string]any{
		"company": foreign.Id, "public_id": 3004, "name": "Foreign Secret Revenue", "code": "4000",
		"type": "income", "subtype": "income", "normal_balance": "credit", "is_active": true,
	})
	bank, err := f.app.FindFirstRecordByData("accounts", "public_id", 3003)
	if err != nil {
		t.Fatal(err)
	}
	date := companyToday(f.company).Format(time.DateOnly)
	journal := f.save("journal_entries", map[string]any{
		"company": foreign.Id, "public_id": 3001, "entry_no": "Foreign Secret Journal",
		"entry_date": date, "is_posted": true, "revision": 1,
	})
	f.save("journal_lines", map[string]any{
		"company": foreign.Id, "public_id": 3001, "journal_entry": journal.Id, "account": bank.Id,
		"is_posted": true, "entry_date": date, "debit_cents": 123456789,
	})
	f.save("journal_lines", map[string]any{
		"company": foreign.Id, "public_id": 3002, "journal_entry": journal.Id, "account": foreignRevenue.Id,
		"is_posted": true, "entry_date": date, "credit_cents": 123456789,
	})
	f.save("payment_methods", map[string]any{
		"company": f.company.Id, "public_id": 3001, "name": "Local Reference Payment", "is_active": true,
	})
	f.save("payment_methods", map[string]any{
		"company": foreign.Id, "public_id": 3003, "name": "Foreign Secret Payment", "is_active": true,
	})
	f.save("classifications", map[string]any{
		"company": f.company.Id, "public_id": 3001, "name": "Local Reference Class", "is_active": true,
	})
	f.save("classifications", map[string]any{
		"company": foreign.Id, "public_id": 3003, "name": "Foreign Secret Class", "is_active": true,
	})
	tests := map[string]struct {
		args map[string]any
		want string
	}{
		"financial-summary-tool":   {nil, "Financial summary for First Company"},
		"profit-and-loss-tool":     {nil, "Net profit: $0.00"},
		"balance-sheet-tool":       {nil, "Total Assets: $0.00"},
		"cash-flow-tool":           {nil, "Statement of Cash Flows for First Company"},
		"trial-balance-tool":       {nil, "The trial balance is in balance"},
		"accounts-receivable-tool": {nil, "No customers currently owe First Company"},
		"accounts-payable-tool":    {nil, "First Company doesn't owe any vendors"},
		"account-balance-tool":     {map[string]any{"account": "Local Reference"}, "Account: 1001 — Local Reference Bank"},
		"sales-report-tool":        {nil, "No sales were recorded"},
		"inventory-status-tool":    {nil, "Local Reference Item"},
		"find-contact-tool":        {map[string]any{"name": "Local Reference"}, "Local Reference Contact (Customer & Vendor)"},
		"list-invoices-tool":       {nil, "No invoices matched"},
		"list-transactions-tool":   {nil, "Transactions for First Company"},
		"sales-tax-tool":           {nil, "No tax agencies are configured for First Company"},
		"form1099-tool":            {nil, "No vendors are flagged"},
		"company-profile-tool":     {nil, "Company profile for First Company"},
		"chart-of-accounts-tool":   {nil, "API id 3001"},
		"items-catalog-tool":       {nil, "API id 3001"},
		"tax-codes-tool":           {nil, "No tax agencies or sales tax codes"},
		"contacts-directory-tool":  {nil, "API id 3001"},
		"payment-methods-tool":     {nil, "Local Reference Payment (API id 3001)"},
		"classes-tool":             {nil, "Local Reference Class (API id 3001)"},
	}
	w := f.request(http.MethodPost, QAPath, key, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, nil, http.StatusOK)
	var catalog struct{ Result struct{ Tools []tool } }
	if err := json.Unmarshal(w.Body.Bytes(), &catalog); err != nil || len(catalog.Result.Tools) != 22 || len(catalog.Result.Tools) != len(tests) {
		t.Fatalf("unexpected tool catalog: %s", w.Body.String())
	}
	for _, spec := range catalog.Result.Tools {
		t.Run(spec.Name, func(t *testing.T) {
			f.t = t
			defer func() { f.t = t }()
			row, ok := tests[spec.Name]
			if !ok || spec.InputSchema == nil {
				t.Fatalf("unexpected tool: %+v", spec)
			}
			denied := f.call(QAPath, limited, spec.Name, row.args)
			if !denied.IsError || !strings.Contains(denied.Content[0].Text, "does not have permission") {
				t.Fatalf("unexpected ability response: %+v", denied)
			}
			out := f.call(QAPath, key, spec.Name, row.args)
			if out.IsError {
				tenant, err := access.New().AuthorizeCompanyByID(f.app, mustPrincipal(t, f, key), f.company.Id,
					access.CompanyAuthOptions{AllowedAudiences: []access.ActorKind{access.ActorAPIKey}})
				if err != nil {
					t.Fatal(err)
				}
				for _, actual := range readServer(access.New()).tools {
					if actual.Name == spec.Name {
						args := make(arguments, len(row.args))
						for k, v := range row.args {
							args[k], _ = json.Marshal(v)
						}
						_, err := actual.run(t.Context(), f.app, tenant, args)
						t.Logf("handler failure: %v", err)
					}
				}
			}
			body := out.Content[0].Text
			if out.IsError || !strings.Contains(body, row.want) || strings.Contains(body, "Foreign Secret") || strings.Contains(body, "Deleted Local") || strings.Contains(body, "$1,234,567.89") {
				t.Fatalf("unexpected result: %+v", out)
			}
		})
	}
	f.t = t
	for _, name := range []string{"Foreign Secret", "Deleted Local"} {
		found := f.call(QAPath, key, "find-contact-tool", map[string]any{"name": name})
		if found.IsError || !strings.HasPrefix(found.Content[0].Text, "No customer or vendor matched") {
			t.Fatalf("visible out-of-scope contact: %+v", found)
		}
	}
}

func mustPrincipal(t *testing.T, fixture *testMCP, key string) *access.Principal {
	t.Helper()
	policy := access.New()
	principal, err := apiv1.NewKeys(policy).AuthenticateAPIKey(t.Context(), fixture.app, key)
	if err != nil {
		t.Fatal(err)
	}
	return principal
}

func TestForm1099ToolReportsBoxes(t *testing.T) {
	f := newTestMCP(t)
	key := f.credential(1, []string{"purchases:read"}, time.Time{}, time.Time{})
	vendor := f.save("contacts", map[string]any{
		"company": f.company.Id, "public_id": 3001, "display_name": "Royalty Vendor",
		"is_vendor": true, "track_1099": true, "tax_number": "12-3456789",
	})
	bank := f.save("accounts", map[string]any{
		"company": f.company.Id, "public_id": 3001, "code": "1001", "name": "Bank",
		"type": "asset", "subtype": "bank", "normal_balance": "debit",
	})
	royalties := f.save("accounts", map[string]any{
		"company": f.company.Id, "public_id": 3002, "code": "6001", "name": "Royalties",
		"type": "expense", "subtype": "expense", "normal_balance": "debit", "form1099_box": "misc_2",
	})
	expense := f.save("expenses", map[string]any{
		"company": f.company.Id, "public_id": 3001, "payee_name": "Royalty Vendor", "payee_contact": vendor.Id,
		"payment_account": bank.Id, "expense_date": "2026-01-02", "amount_cents": 1000, "status": "posted",
	})
	f.save("expense_lines", map[string]any{
		"company": f.company.Id, "public_id": 3001, "expense": expense.Id, "account": royalties.Id, "amount_cents": 1000,
	})
	result := f.call(QAPath, key, "form1099-tool", map[string]any{"year": 2026})
	for _, want := range []string{
		"Royalty Vendor (contact ID 3001)", "Tax ID 12-3456789", "NEC Box 1 $0.00",
		"MISC Box 2 $10.00", "Unassigned $0.00", "Files 1099-NEC No", "Files 1099-MISC Yes", "Totals",
	} {
		if result.IsError || !strings.Contains(result.Content[0].Text, want) {
			t.Fatalf("expected %q in tool output: %+v", want, result)
		}
	}
	untracked := f.save("contacts", map[string]any{
		"company": f.company.Id, "public_id": 3002, "display_name": "Untracked Vendor",
		"is_vendor": true, "is_active": true,
	})
	small := f.save("expenses", map[string]any{
		"company": f.company.Id, "public_id": 3002, "payee_name": "Untracked Vendor", "payee_contact": untracked.Id,
		"payment_account": bank.Id, "expense_date": "2026-01-02", "amount_cents": 999, "status": "posted",
	})
	f.save("expense_lines", map[string]any{
		"company": f.company.Id, "public_id": 3002, "expense": small.Id, "account": royalties.Id, "amount_cents": 999,
	})
	args := map[string]any{"year": 2026, "vendors": "all", "accounts": "allowed", "thresholds": "ignore", "form": "misc"}
	filtered := f.call(QAPath, key, "form1099-tool", args)
	body := filtered.Content[0].Text
	if filtered.IsError || !strings.Contains(body, "Untracked Vendor") || !strings.Contains(body, "MISC Box 2 $9.99") ||
		!strings.Contains(body, "Files 1099-MISC No") || strings.Contains(body, "NEC") || strings.Contains(body, "Unassigned") {
		t.Fatalf("unexpected filtered output: %+v", filtered)
	}
	args["thresholds"] = "use"
	threshold := f.call(QAPath, key, "form1099-tool", args)
	if text := threshold.Content[0].Text; threshold.IsError || !strings.Contains(text, "Royalty Vendor") || strings.Contains(text, "Untracked Vendor") {
		t.Fatalf("expected below-threshold vendor to be filtered: %+v", threshold)
	}
	for _, field := range []string{"vendors", "accounts", "thresholds", "form"} {
		invalid := f.call(QAPath, key, "form1099-tool", map[string]any{"year": 2026, field: "invalid"})
		if !invalid.IsError || invalid.Content[0].Text != errInvalidArguments.Error() {
			t.Errorf("expected invalid %s to be rejected: %+v", field, invalid)
		}
	}
}

func TestForm1099ToolUnassignedCheckPayments(t *testing.T) {
	f := newTestMCP(t)
	key := f.credential(1, []string{"purchases:read"}, time.Time{}, time.Time{})
	const name = "Tom's A/C Service"
	vendor := f.save("contacts", map[string]any{
		"company": f.company.Id, "public_id": 3001, "display_name": name, "is_vendor": true, "track_1099": true,
	})
	bank := f.save("accounts", map[string]any{
		"company": f.company.Id, "public_id": 3001, "code": "100", "name": "Bank",
		"type": "asset", "subtype": "bank", "normal_balance": "debit",
	})
	inventory := f.save("accounts", map[string]any{
		"company": f.company.Id, "public_id": 3002, "code": "121", "name": "Inventory",
		"type": "asset", "subtype": "inventory", "normal_balance": "debit",
	})
	check := f.save("cheques", map[string]any{
		"company": f.company.Id, "public_id": 3001, "cheque_no": "101", "cheque_date": "2025-01-02",
		"payee_contact": vendor.Id, "bank_account": bank.Id, "amount_cents": 350000, "status": "posted",
	})
	f.save("cheque_lines", map[string]any{
		"company": f.company.Id, "public_id": 3001, "cheque": check.Id, "account": inventory.Id, "amount_cents": 350000,
	})
	args := map[string]any{"year": 2025, "thresholds": "use"}
	result := f.call(QAPath, key, "form1099-tool", args)
	for _, want := range []string{
		name, "NEC Box 1 $0.00", "Unassigned $3,500.00", "Files 1099-NEC Yes", "Files 1099-MISC No",
		"Unassigned amounts count toward the 1099-NEC filing threshold",
	} {
		if result.IsError || !strings.Contains(result.Content[0].Text, want) {
			t.Fatalf("expected %q in tool output: %+v", want, result)
		}
	}
	for _, filters := range []map[string]any{
		{"year": 2025, "thresholds": "use", "accounts": "allowed"},
		{"year": 2025, "thresholds": "use", "form": "misc"},
	} {
		result := f.call(QAPath, key, "form1099-tool", filters)
		if result.IsError || !strings.Contains(result.Content[0].Text, "No vendors match") {
			t.Fatalf("expected no vendors with %v: %+v", filters, result)
		}
	}
}

func TestAccountBalancePaginationAndOrder(t *testing.T) {
	f := newTestMCP(t)
	key := f.credential(1, []string{"accounting:read"}, time.Time{}, time.Time{})
	bank := f.save("accounts", map[string]any{
		"company": f.company.Id, "public_id": 3101, "code": "101", "name": "Savings",
		"type": "asset", "subtype": "bank", "normal_balance": "debit", "is_active": true,
	})
	income := f.save("accounts", map[string]any{
		"company": f.company.Id, "public_id": 3102, "code": "401", "name": "Revenue",
		"type": "income", "subtype": "income", "normal_balance": "credit", "is_active": true,
	})
	for i := 1; i <= 15; i++ {
		day := time.Date(2025, time.January, i, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
		je := f.save("journal_entries", map[string]any{
			"company": f.company.Id, "public_id": 3100 + i, "entry_no": "JE-" + day,
			"entry_date": day, "memo": "Deposit " + day, "is_posted": true, "revision": 1,
		})
		f.save("journal_lines", map[string]any{
			"company": f.company.Id, "public_id": 4100 + i, "journal_entry": je.Id, "account": bank.Id,
			"is_posted": true, "entry_date": day, "debit_cents": 1000,
		})
		f.save("journal_lines", map[string]any{
			"company": f.company.Id, "public_id": 5100 + i, "journal_entry": je.Id, "account": income.Id,
			"is_posted": true, "entry_date": day, "credit_cents": 1000,
		})
	}

	// Default returns up to 50 lines (more than the old 10-line cap) with split account.
	all := f.call(QAPath, key, "account-balance-tool", map[string]any{"account": "101", "start": "2025-01-01", "end": "2025-01-31"})
	if all.IsError || !strings.Contains(all.Content[0].Text, "showing 1–15 of 15, most recent first") ||
		!strings.Contains(all.Content[0].Text, "JE-2025-01-01") || !strings.Contains(all.Content[0].Text, "JE-2025-01-15") ||
		!strings.Contains(all.Content[0].Text, "[Revenue]") {
		t.Fatalf("unexpected default account balance output: %+v", all)
	}

	// Explicit pagination with chronological order.
	page1 := f.call(QAPath, key, "account-balance-tool", map[string]any{
		"account": "101", "start": "2025-01-01", "end": "2025-01-31", "limit": 6, "offset": 0, "order": "asc",
	})
	if page1.IsError || !strings.Contains(page1.Content[0].Text, "showing 1–6 of 15, chronological") ||
		!strings.Contains(page1.Content[0].Text, "JE-2025-01-01") || strings.Contains(page1.Content[0].Text, "JE-2025-01-07") ||
		!strings.Contains(page1.Content[0].Text, "Pass offset=6") {
		t.Fatalf("unexpected page 1 output: %+v", page1)
	}
	page2 := f.call(QAPath, key, "account-balance-tool", map[string]any{
		"account": "101", "start": "2025-01-01", "end": "2025-01-31", "limit": 6, "offset": 6, "order": "asc",
	})
	if page2.IsError || !strings.Contains(page2.Content[0].Text, "showing 7–12 of 15, chronological") ||
		!strings.Contains(page2.Content[0].Text, "JE-2025-01-07") || !strings.Contains(page2.Content[0].Text, "Pass offset=12") {
		t.Fatalf("unexpected page 2 output: %+v", page2)
	}
	invalid := f.call(QAPath, key, "account-balance-tool", map[string]any{"account": "101", "order": "random"})
	if !invalid.IsError || !strings.Contains(invalid.Content[0].Text, `Invalid "order"`) {
		t.Fatalf("expected invalid order error: %+v", invalid)
	}
}

func TestListTransactionsTool(t *testing.T) {
	f := newTestMCP(t)
	key := f.credential(1, []string{"accounting:read"}, time.Time{}, time.Time{})
	card := f.save("accounts", map[string]any{
		"company": f.company.Id, "public_id": 3201, "code": "210", "name": "Credit Card",
		"type": "liability", "subtype": "credit_card", "normal_balance": "credit", "is_active": true,
	})
	software := f.save("accounts", map[string]any{
		"company": f.company.Id, "public_id": 3202, "code": "620", "name": "Software",
		"type": "expense", "subtype": "expense", "normal_balance": "debit", "is_active": true,
	})
	vendor := f.save("contacts", map[string]any{
		"company": f.company.Id, "public_id": 3201, "display_name": "GitHub",
		"is_vendor": true, "is_active": true,
	})
	for i := 1; i <= 3; i++ {
		day := time.Date(2025, time.March, i, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
		je := f.save("journal_entries", map[string]any{
			"company": f.company.Id, "public_id": 3200 + i, "entry_no": "EXP-" + day,
			"entry_date": day, "source_kind": "expense", "memo": "Monthly plan", "is_posted": true, "revision": 1,
		})
		f.save("journal_lines", map[string]any{
			"company": f.company.Id, "public_id": 4200 + i, "journal_entry": je.Id, "account": software.Id,
			"contact": vendor.Id, "is_posted": true, "entry_date": day, "debit_cents": 4900,
		})
		f.save("journal_lines", map[string]any{
			"company": f.company.Id, "public_id": 5200 + i, "journal_entry": je.Id, "account": card.Id,
			"contact": vendor.Id, "is_posted": true, "entry_date": day, "credit_cents": 4900,
		})
	}

	// Page 1 across all accounts (6 total lines, 4 per page).
	p1 := f.call(QAPath, key, "list-transactions-tool", map[string]any{
		"start": "2025-03-01", "end": "2025-03-31", "page": 1, "per_page": 4,
	})
	for _, want := range []string{
		"6 line(s)", "Page 1 of 2 (showing 1–4 of 6, chronological)",
		"620 — Software | GitHub | debit $49.00, credit $0.00 — Monthly plan",
		"210 — Credit Card | GitHub | debit $0.00, credit $49.00 — Monthly plan",
		"Pass page=2 (with per_page=4)",
	} {
		if p1.IsError || !strings.Contains(p1.Content[0].Text, want) {
			t.Fatalf("missing %q in page 1 output: %+v", want, p1)
		}
	}

	// Filter by account, contact, and source.
	filtered := f.call(QAPath, key, "list-transactions-tool", map[string]any{
		"start": "2025-03-01", "end": "2025-03-31", "account": "620", "contact": "GitHub", "source": "expense",
	})
	if filtered.IsError || !strings.Contains(filtered.Content[0].Text, "3 line(s)") ||
		!strings.Contains(filtered.Content[0].Text, "620 — Software | GitHub") ||
		strings.Contains(filtered.Content[0].Text, "210 — Credit Card") {
		t.Fatalf("unexpected filtered output: %+v", filtered)
	}

	// Invalid source returns an error.
	bad := f.call(QAPath, key, "list-transactions-tool", map[string]any{"source": "bogus"})
	if !bad.IsError || !strings.Contains(bad.Content[0].Text, "Unknown source filter") {
		t.Fatalf("expected invalid source error: %+v", bad)
	}
}
