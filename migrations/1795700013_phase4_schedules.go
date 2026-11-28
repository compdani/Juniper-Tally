package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

// scheduleRunStatuses is the company-integrity run state. Values match
// internal/scheduler status constants. This migration does not add the rest
// of the Phase 4 job, outbox, or ingress collections and does not change ll_jobs.
var scheduleRunStatuses = []string{
	"queued",
	"running",
	"completed",
	"anomaly",
	"failed",
}

func init() {
	m.Register(func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return fmt.Errorf("find companies collection: %w", err)
		}

		col := core.NewBaseCollection("ll_schedule_runs")
		col.Fields.Add(
			singleRelation("company", companies.Id, true),
			&core.TextField{Name: "kind", Required: true, Max: 80},
			&core.TextField{Name: "window_on", Required: true, Max: 10, Pattern: `^[0-9]{4}-[0-9]{2}-[0-9]{2}$`},
			&core.TextField{Name: "dedupe_key", Required: true, Max: 200},
			&core.SelectField{Name: "status", Values: scheduleRunStatuses, Required: true, MaxSelect: 1},
			&core.NumberField{Name: "attempt", OnlyInt: true, Min: types.Pointer(0.0)},
			&core.NumberField{Name: "max_attempts", OnlyInt: true, Required: true, Min: types.Pointer(1.0)},
			&core.TextField{Name: "lease_token", Max: 80},
			&core.TextField{Name: "lease_deadline", Max: 40},
			&core.TextField{Name: "worker_id", Max: 120},
			&core.TextField{Name: "last_error", Max: 500},
			&core.JSONField{Name: "result", MaxSize: 65536},
			&core.TextField{Name: "available_at", Required: true, Max: 40},
			&core.TextField{Name: "started_at", Max: 40},
			&core.TextField{Name: "finished_at", Max: 40},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		col.AddIndex("idx_ll_schedule_runs_dedupe", true, "`dedupe_key`", "")
		col.AddIndex("idx_ll_schedule_runs_company_window", true, "`company`, `kind`, `window_on`", "")
		col.AddIndex("idx_ll_schedule_runs_claim", false, "`kind`, `status`, `available_at`", "")
		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("create ll_schedule_runs collection: %w", err)
		}
		return nil
	}, func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("ll_schedule_runs")
		if err != nil || col == nil {
			return nil
		}
		if err := txApp.Delete(col); err != nil {
			return fmt.Errorf("delete ll_schedule_runs collection: %w", err)
		}
		return nil
	})
}
