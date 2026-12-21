package jobs

import (
	"context"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func TestShutdownReleasesUndeliveredWork(t *testing.T) {
	app := testApp(t)
	intent, err := Enqueue(app, Job, Intent{Kind: "calculate", DedupeKey: "calculate:shutdown", AvailableAt: time.Now().UTC(), MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	parent, stop := context.WithCancel(context.Background())
	h := Handler{Queue: Job, Kind: "calculate", Run: func(ctx context.Context, _ *Lease) error {
		stop()
		<-ctx.Done()
		return ctx.Err()
	}}
	if found, _ := RunOne(parent, app, h); !found {
		t.Fatal("no work claimed")
	}
	rec, err := app.FindRecordById(string(Job), intent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rec.GetString("status") != "queued" || rec.GetInt("attempts") != 0 || rec.GetString("lease_token") != "" {
		t.Fatalf("released job = status %s attempts %d", rec.GetString("status"), rec.GetInt("attempts"))
	}
	// The released job runs again and is not counted as a failed attempt.
	found, err := RunOne(context.Background(), app, Handler{Queue: Job, Kind: "calculate", Run: func(context.Context, *Lease) error { return nil }})
	if !found || err != nil {
		t.Fatalf("rerun = %v, %v", found, err)
	}
	rec, err = app.FindRecordById(string(Job), intent.ID)
	if err != nil || rec.GetString("status") != "completed" {
		t.Fatalf("rerun status = %s, %v", rec.GetString("status"), err)
	}
}

func TestExpiredFinalAttemptNotifiesFailureObserver(t *testing.T) {
	app := testApp(t)
	var observed []Work
	if err := ObserveTerminalFailures(app, func(_ core.App, w Work) error {
		observed = append(observed, w)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	clock := func() time.Time { return now }
	intent, err := Enqueue(app, Job, Intent{Kind: "calculate", DedupeKey: "calculate:expired", AvailableAt: now, MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	if lease, err := claim(app, Job, "calculate", clock, time.Minute, false); err != nil || lease == nil {
		t.Fatalf("claim = %v, %v", lease, err)
	}
	now = now.Add(2 * time.Minute)
	if lease, err := claim(app, Job, "calculate", clock, time.Minute, false); err != nil || lease != nil {
		t.Fatalf("expired claim = %v, %v", lease, err)
	}
	rec, err := app.FindRecordById(string(Job), intent.ID)
	if err != nil || rec.GetString("status") != "failed" {
		t.Fatalf("expired status = %s, %v", rec.GetString("status"), err)
	}
	if len(observed) != 1 || observed[0].ID != intent.ID || observed[0].Kind != "calculate" {
		t.Fatalf("observed = %#v", observed)
	}
}

func TestRunOneForCompanyLeavesOtherTenantsQueued(t *testing.T) {
	app := testApp(t)
	now := time.Now().UTC()
	other, err := Enqueue(app, Outbox, Intent{Kind: "send", CompanyID: "", DedupeKey: "send:other", AvailableAt: now})
	if err != nil {
		t.Fatal(err)
	}
	found, err := RunOneForCompany(context.Background(), app, "company-a", Handler{Queue: Outbox, Kind: "send", Run: func(context.Context, *Lease) error { return nil }})
	if found || err != nil {
		t.Fatalf("scoped run claimed another tenant's work: %v, %v", found, err)
	}
	rec, err := app.FindRecordById(string(Outbox), other.ID)
	if err != nil || rec.GetInt("attempts") != 0 {
		t.Fatalf("other work touched: %v", err)
	}
}
