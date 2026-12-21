package maintenance

import (
	"context"
	"errors"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
)

func TestSoftDeletedRecurringScheduleNeverRuns(t *testing.T) {
	app := maintenanceApp(t)
	makeForeignCompany(t, app, "deleted-recurring")
	company, err := app.FindFirstRecordByData("companies", "slug", "deleted-recurring")
	if err != nil {
		t.Fatal(err)
	}
	actor, err := access.NewWorkerPrincipal(app, RecurringCompanyKind, "test-token", company.Id)
	if err != nil {
		t.Fatal(err)
	}
	col, err := app.FindCollectionByNameOrId("recurring_journal_entries")
	if err != nil {
		t.Fatal(err)
	}
	template := core.NewRecord(col)
	for key, value := range map[string]any{
		"company": company.Id, "name": "Deleted accrual", "frequency": "monthly", "day_anchor": "day_of_month",
		"day_of_month": 1, "start_date": "2026-01-01", "next_run_date": "2026-01-01", "end_type": "never",
		"is_active": true, "template": recurringJournalTemplate{Memo: "x"},
		"deleted_at": time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	} {
		template.Set(key, value)
	}
	if err := app.Save(template); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)
	if err := app.RunInTransaction(func(tx core.App) error {
		return generateRecurring(context.Background(), tx, actor, "recurring_journal_entries", template.Id, at)
	}); err != nil {
		t.Fatal(err)
	}
	_, err = GenerateRecurringOne(context.Background(), app, actor, "recurring_journal_entries", template.Id, at)
	if !errors.Is(err, ErrRecurringNotFound) {
		t.Fatalf("manual generation of deleted schedule = %v", err)
	}
	reloaded, err := app.FindRecordById("recurring_journal_entries", template.Id)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.GetString("next_run_date") != "2026-01-01" || reloaded.GetInt("occurrences_generated") != 0 {
		t.Fatalf("deleted schedule advanced: next %s count %d", reloaded.GetString("next_run_date"), reloaded.GetInt("occurrences_generated"))
	}
}
