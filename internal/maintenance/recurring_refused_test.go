package maintenance

import (
	"context"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/jobs"
	"github.com/compdani/lineledger/internal/ledger"
)

// A schedule that can't make its document says why instead of failing daily.
func TestRefusedRecurringInvoicePausesWithReason(t *testing.T) {
	app := maintenanceApp(t)
	makeForeignCompany(t, app, "refused-recurring")
	company, err := app.FindFirstRecordByData("companies", "slug", "refused-recurring")
	if err != nil {
		t.Fatal(err)
	}
	insert := func(table string, values map[string]any) *core.Record {
		t.Helper()
		col, err := app.FindCollectionByNameOrId(table)
		if err != nil {
			t.Fatal(err)
		}
		rec := core.NewRecord(col)
		rec.Set("company", company.Id)
		for key, value := range values {
			rec.Set(key, value)
		}
		if err := app.Save(rec); err != nil {
			t.Fatal(err)
		}
		return rec
	}
	insert("accounts", map[string]any{"public_id": 2, "code": "4000", "name": "Sales", "subtype": "income", "type": "income", "normal_balance": "credit", "is_active": true})
	insert("accounts", map[string]any{"public_id": 1, "code": "1200", "name": "Receivables", "subtype": "accounts_receivable", "type": "asset", "normal_balance": "debit", "is_active": true, "is_system": true})
	euros := insert("accounts", map[string]any{"public_id": 3, "code": "1201", "name": "Receivables EUR", "subtype": "accounts_receivable", "type": "asset", "normal_balance": "debit", "is_active": true, "is_system": true, "currency_code": "EUR"})
	insert("contacts", map[string]any{"public_id": 8, "display_name": "Vendor now", "is_vendor": true, "is_active": true})
	schedule := insert("recurring_documents", map[string]any{
		"name": "Subscription", "document_kind": "invoice", "frequency": "monthly", "day_anchor": "day_of_month", "day_of_month": 1,
		"start_date": "2026-01-01", "next_run_date": "2026-01-01", "end_type": "never", "is_active": true, "automation_mode": "post",
		"template": recurringDocumentTemplate{ContactID: 8, Lines: []ledger.DocumentLineInput{{AccountID: 2, Quantity: "1", UnitPriceCents: 100}}},
	})
	insert("company_currencies", map[string]any{"currency_code": "EUR", "is_active": true, "ar_account": euros.Id})
	insert("contacts", map[string]any{"public_id": 9, "display_name": "Euro customer", "is_customer": true, "is_active": true, "currency_code": "EUR"})
	waiting := insert("recurring_documents", map[string]any{
		"name": "Euro", "document_kind": "invoice", "frequency": "monthly", "day_anchor": "day_of_month", "day_of_month": 1,
		"start_date": "2026-02-01", "next_run_date": "2026-02-01", "end_type": "never", "is_active": true, "automation_mode": "post",
		"template": recurringDocumentTemplate{ContactID: 9, Lines: []ledger.DocumentLineInput{{AccountID: 2, Quantity: "1", UnitPriceCents: 100}}},
	})
	if _, err := jobs.Enqueue(app, jobs.Job, jobs.Intent{CompanyID: company.Id, Kind: RecurringCompanyKind, DedupeKey: "refused",
		Payload: jobs.Window{Start: time.Date(2026, 2, 3, 12, 0, 0, 0, time.UTC)}}); err != nil {
		t.Fatal(err)
	}
	service := New(app, Settings{})
	if err := jobs.Bind(app, 1, jobs.Handler{Queue: jobs.Job, Kind: RecurringCompanyKind, Run: service.recurringForCompany}); err != nil {
		t.Fatal(err)
	}
	router, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	app.OnServe().Unbind("__pbCronStart__")
	if err := app.OnServe().Trigger(&core.ServeEvent{App: app, Router: router}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(15 * time.Millisecond) {
		schedule, err = app.FindRecordById("recurring_documents", schedule.Id)
		if err != nil {
			t.Fatal(err)
		}
		waiting, err = app.FindRecordById("recurring_documents", waiting.Id)
		if err != nil {
			t.Fatal(err)
		}
		if !schedule.GetBool("is_active") && waiting.GetString("paused_reason") != "" {
			break
		}
	}
	if schedule.GetBool("is_active") || !strings.HasSuffix(schedule.GetString("paused_reason"), "is not a customer") ||
		strings.HasPrefix(schedule.GetString("paused_reason"), "invalid document") || schedule.GetString("next_run_date") != "2026-01-01" {
		t.Fatalf("schedule = %v", schedule)
	}
	if !waiting.GetBool("is_active") || !strings.Contains(waiting.GetString("paused_reason"), "no exchange rate from EUR") ||
		waiting.GetString("next_run_date") != "2026-02-01" {
		t.Fatalf("waiting schedule = %v", waiting)
	}
	// With the rate on file the next run makes the invoice and drops the note.
	insert("exchange_rates", map[string]any{"base_code": "EUR", "quote_code": company.GetString("currency_code"), "rate_date": "2026-02-01", "rate": "1.5", "source": "manual"})
	actor, err := access.NewWorkerPrincipal(app, RecurringCompanyKind, "test-token", company.Id)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.RunInTransaction(func(tx core.App) error {
		return generateRecurring(context.Background(), tx, actor, "recurring_documents", waiting.Id, time.Date(2026, 2, 4, 12, 0, 0, 0, time.UTC))
	}); err != nil {
		t.Fatal(err)
	}
	waiting, err = app.FindRecordById("recurring_documents", waiting.Id)
	if err != nil || waiting.GetString("paused_reason") != "" || waiting.GetString("next_run_date") != "2026-03-01" {
		t.Fatalf("schedule after the rate arrived = %v, %v", waiting, err)
	}
	if made, err := app.CountRecords("invoices"); err != nil || made != 1 {
		t.Fatalf("invoices = %d, %v", made, err)
	}
}
