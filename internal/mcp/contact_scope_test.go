package mcp

import (
	"strings"
	"testing"
	"time"

	"github.com/compdani/lineledger/internal/access"
)

func TestAPIKeyHonorsDisabledSections(t *testing.T) {
	f := newTestMCP(t)
	key := f.credential(1, []string{"*"}, time.Time{}, time.Time{})
	f.save("site_settings", map[string]any{
		"key": access.SiteSettingDisabledSections, "enabled": true, "value": []string{"customers", "vendors", "inventory"},
	})
	for _, name := range []string{"contacts-directory-tool", "find-contact-tool", "inventory-status-tool", "list-invoices-tool"} {
		out := f.call(QAPath, key, name, map[string]any{"name": "x"})
		if !out.IsError || !strings.Contains(out.Content[0].Text, "does not have permission") {
			t.Fatalf("%s ran with its section disabled: %+v", name, out)
		}
	}
	// Tools in sections that remain enabled still work.
	if out := f.call(QAPath, key, "chart-of-accounts-tool", nil); out.IsError {
		t.Fatalf("chart of accounts refused: %+v", out)
	}
}

func TestContactToolsDoNotCrossSalesAndPurchases(t *testing.T) {
	f := newTestMCP(t)
	sales := f.credential(1, []string{"sales:read"}, time.Time{}, time.Time{})
	purchases := f.credential(2, []string{"purchases:read"}, time.Time{}, time.Time{})
	f.save("contacts", map[string]any{
		"company": f.company.Id, "public_id": 4001, "display_name": "Only Customer Co",
		"is_customer": true, "is_active": true,
	})
	f.save("contacts", map[string]any{
		"company": f.company.Id, "public_id": 4002, "display_name": "Only Vendor Co",
		"is_vendor": true, "is_active": true,
	})
	f.save("contacts", map[string]any{
		"company": f.company.Id, "public_id": 4003, "display_name": "Both Ways Co",
		"is_customer": true, "is_vendor": true, "is_active": true,
	})

	dir := f.call(QAPath, sales, "contacts-directory-tool", nil).Content[0].Text
	if !strings.Contains(dir, "Only Customer Co") || strings.Contains(dir, "Only Vendor Co") || strings.Contains(dir, "& Vendor") {
		t.Fatalf("sales-only directory = %s", dir)
	}
	dir = f.call(QAPath, purchases, "contacts-directory-tool", nil).Content[0].Text
	if !strings.Contains(dir, "Only Vendor Co") || strings.Contains(dir, "Only Customer Co") || strings.Contains(dir, "Customer &") || strings.Contains(dir, "— Customer") {
		t.Fatalf("purchases-only directory = %s", dir)
	}

	found := f.call(QAPath, sales, "find-contact-tool", map[string]any{"name": "Only Vendor"}).Content[0].Text
	if !strings.HasPrefix(found, "No customer or vendor matched") {
		t.Fatalf("sales key found a vendor: %s", found)
	}
	found = f.call(QAPath, sales, "find-contact-tool", map[string]any{"name": "Both Ways"}).Content[0].Text
	if !strings.Contains(found, "AR balance") || strings.Contains(found, "AP balance") || strings.Contains(found, "Payable") {
		t.Fatalf("sales key read payables: %s", found)
	}
	found = f.call(QAPath, purchases, "find-contact-tool", map[string]any{"name": "Both Ways"}).Content[0].Text
	if !strings.Contains(found, "AP balance") || strings.Contains(found, "AR balance") || strings.Contains(found, "Receivable") {
		t.Fatalf("purchases key read receivables: %s", found)
	}
}
