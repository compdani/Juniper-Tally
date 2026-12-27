package maintenance

import (
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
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
	insert("contacts", map[string]any{"public_id": 8, "display_name": "Vendor now", "is_vendor": true, "is_active": true})
	schedule := insert("recurring_documents", map[string]any{
		"name": "Subscription", "document_kind": "invoice", "frequency": "monthly", "day_anchor": "day_of_month", "day_of_month": 1,
		"start_date": "2026-01-01", "next_run_date": "2026-01-01", "end_type": "never", "is_active": true, "automation_mode": "post",
		"template": recurringDocumentTemplate{ContactID: 8, Lines: []ledger.DocumentLineInput{{AccountID: 2, Quantity: "1", UnitPriceCents: 100}}},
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
		if !schedule.GetBool("is_active") {
			break
		}
	}
	if schedule.GetBool("is_active") || !strings.HasSuffix(schedule.GetString("paused_reason"), "is not a customer") ||
		strings.HasPrefix(schedule.GetString("paused_reason"), "invalid document") || schedule.GetString("next_run_date") != "2026-01-01" {
		t.Fatalf("schedule = %v", schedule)
	}
	if made, err := app.CountRecords("invoices"); err != nil || made != 0 {
		t.Fatalf("invoices = %d, %v", made, err)
	}
}
