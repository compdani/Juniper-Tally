package maintenance

import (
	"context"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/jobs"
)

func siteAdmin(t *testing.T, app core.App, email string) *core.Record {
	t.Helper()
	col, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	rec := core.NewRecord(col)
	rec.Set("name", "Operator")
	rec.SetEmail(email)
	rec.SetPassword("CorrectHorseBattery9!")
	rec.Set("verified", true)
	rec.Set("active", true)
	rec.Set("site_admin", true)
	if err := app.Save(rec); err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestOperatorAlertsFallBackToSiteAdminsAndDedupe(t *testing.T) {
	app := maintenanceApp(t)
	first := siteAdmin(t, app, "first@example.test")
	second := siteAdmin(t, app, "second@example.test")
	service := New(app, Settings{})
	start := time.Now().UTC().Truncate(time.Hour).Add(time.Hour)
	recorded := start.Add(-time.Minute)
	col, err := app.FindCollectionByNameOrId("security_events")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < service.SecurityFailedLogins; i++ {
		event := core.NewRecord(col)
		event.Set("event", "login_failed")
		event.Set("recorded_at", recorded)
		event.Set("ip_address", "198.51.100.7")
		event.Set("attempted_email", "attacker@example.test")
		if err := app.Save(event); err != nil {
			t.Fatal(err)
		}
	}
	result, err := service.RunSecurityMonitor(context.Background(), start, time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	if result.IPSpikes == 0 {
		t.Fatalf("findings = %+v", result)
	}
	alerts, err := app.FindRecordsByFilter(string(jobs.Outbox), "kind = {:kind}", "created", 0, 0, dbx.Params{"kind": OperatorMailKind})
	if err != nil {
		t.Fatal(err)
	}
	if len(alerts) != 2 {
		t.Fatalf("fallback alerts = %d, want 2 site admins", len(alerts))
	}
	recipients := map[string]bool{}
	for _, alert := range alerts {
		var payload Alert
		if err := alert.UnmarshalJSONField("payload", &payload); err != nil {
			t.Fatal(err)
		}
		recipients[payload.Recipient] = true
		if !payload.SiteAdminOnly {
			t.Fatalf("fallback alert is not marked site-admin-only: %+v", payload)
		}
	}
	if !recipients[first.Email()] || !recipients[second.Email()] {
		t.Fatalf("recipients = %v", recipients)
	}
	// Re-running the same window is a dedupe no-op.
	if _, err := service.RunSecurityMonitor(context.Background(), start, time.Hour, true); err != nil {
		t.Fatal(err)
	}
	alerts, _ = app.FindRecordsByFilter(string(jobs.Outbox), "kind = {:kind}", "created", 0, 0, dbx.Params{"kind": OperatorMailKind})
	if len(alerts) != 2 {
		t.Fatalf("dedupe produced %d alerts", len(alerts))
	}
	// --no-alert reports without queueing.
	if _, err := service.RunSecurityMonitor(context.Background(), start.Add(time.Hour), time.Hour, false); err != nil {
		t.Fatal(err)
	}
	alerts, _ = app.FindRecordsByFilter(string(jobs.Outbox), "kind = {:kind}", "created", 0, 0, dbx.Params{"kind": OperatorMailKind})
	if len(alerts) != 2 {
		t.Fatalf("no-alert queued %d alerts", len(alerts))
	}
}

func TestFailedJobAlertFallsBackAndRechecksAtSend(t *testing.T) {
	app := maintenanceApp(t)
	admin := siteAdmin(t, app, "ops@example.test")
	service := New(app, Settings{})
	now := time.Now().UTC()
	queued, err := jobs.Enqueue(app, jobs.Job, jobs.Intent{Kind: "test.recheck", DedupeKey: "recheck:one"})
	if err != nil {
		t.Fatal(err)
	}
	job, err := app.FindRecordById(string(jobs.Job), queued.ID)
	if err != nil {
		t.Fatal(err)
	}
	job.Set("status", "failed")
	job.Set("terminal_at", now.Add(-time.Minute))
	job.Set("last_error", "provider secret")
	if err := app.Save(job); err != nil {
		t.Fatal(err)
	}
	start := now.Truncate(time.Hour).Add(time.Hour)
	total, err := service.RunFailedJobsMonitor(context.Background(), start, time.Hour, true)
	if err != nil || total == 0 {
		t.Fatalf("failed jobs = %d, err = %v", total, err)
	}
	alerts, err := app.FindRecordsByFilter(string(jobs.Outbox), "kind = {:kind}", "", 0, 0, dbx.Params{"kind": OperatorMailKind})
	if err != nil || len(alerts) != 1 {
		t.Fatalf("alerts = %d, err = %v", len(alerts), err)
	}
	var payload Alert
	if err := alerts[0].UnmarshalJSONField("payload", &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Recipient != admin.Email() || payload.Check != "failed_jobs" {
		t.Fatalf("payload = %+v", payload)
	}
	if strings.Contains(alerts[0].GetString("payload"), "provider secret") {
		t.Fatal("alert leaked the provider error")
	}

	// Recipient loses the site-admin flag before delivery: the alert is marked
	// delivered with an ineligible reason instead of being emailed.
	admin.Set("site_admin", false)
	if err := app.Save(admin); err != nil {
		t.Fatal(err)
	}
	if err := service.Bind(); err != nil {
		t.Fatal(err)
	}
	if err := app.OnServe().Trigger(&core.ServeEvent{App: app}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		row, err := app.FindRecordById(string(jobs.Outbox), alerts[0].Id)
		if err != nil {
			t.Fatal(err)
		}
		if row.GetString("state") == "delivered" {
			if row.GetString("delivery_receipt") != "rechecked:ineligible" {
				t.Fatalf("receipt = %q", row.GetString("delivery_receipt"))
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("alert state = %q", row.GetString("state"))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAlertRecheckSkipsAnAgedOutWindow(t *testing.T) {
	app := maintenanceApp(t)
	service := New(app, Settings{})
	start := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Hour)
	if err := service.enqueueManualAlert(Alert{
		Recipient: "ops@example.test", Subject: "Security anomalies detected", Text: "old window",
		Check: "security", WindowStart: start.Add(-time.Hour), WindowEnd: start,
	}, "security:monitor", start); err != nil {
		t.Fatal(err)
	}
	alerts, err := app.FindRecordsByFilter(string(jobs.Outbox), "kind = {:kind}", "", 0, 0, dbx.Params{"kind": OperatorMailKind})
	if err != nil || len(alerts) != 1 {
		t.Fatalf("alerts = %d, err = %v", len(alerts), err)
	}
	if err := service.Bind(); err != nil {
		t.Fatal(err)
	}
	if err := app.OnServe().Trigger(&core.ServeEvent{App: app}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		row, err := app.FindRecordById(string(jobs.Outbox), alerts[0].Id)
		if err != nil {
			t.Fatal(err)
		}
		if row.GetString("state") == "delivered" {
			if row.GetString("delivery_receipt") != "rechecked:clear" {
				t.Fatalf("receipt = %q", row.GetString("delivery_receipt"))
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("alert state = %q", row.GetString("state"))
		}
		time.Sleep(10 * time.Millisecond)
	}
}
