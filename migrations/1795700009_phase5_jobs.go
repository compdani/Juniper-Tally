package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

var jobStatuses = []string{
	"queued",
	"running",
	"completed",
	"failed",
	"canceled",
}

func init() {
	m.Register(func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return fmt.Errorf("find companies collection: %w", err)
		}
		users, err := txApp.FindCollectionByNameOrId("users")
		if err != nil {
			return fmt.Errorf("find users collection: %w", err)
		}
		runs, err := txApp.FindCollectionByNameOrId("data_migration_runs")
		if err != nil {
			return fmt.Errorf("find data_migration_runs collection: %w", err)
		}

		// Add fencing_token to data_migration_runs so rollback/abandon immediately
		// invalidates any in-flight background replay worker before it can commit.
		runs.Fields.Add(
			&core.NumberField{Name: "fencing_token", OnlyInt: true, Min: types.Pointer(0.0)},
		)
		if err := txApp.Save(runs); err != nil {
			return fmt.Errorf("add fencing_token to data_migration_runs: %w", err)
		}

		col := core.NewBaseCollection("ll_jobs")
		col.Fields.Add(
			singleRelation("company", companies.Id, true),
			singleRelation("run", runs.Id, false),
			singleRelation("requested_by", users.Id, false),
			&core.TextField{Name: "kind", Required: true, Max: 80},
			&core.SelectField{Name: "status", Values: jobStatuses, Required: true, MaxSelect: 1},
			&core.NumberField{Name: "fencing_token", OnlyInt: true, Min: types.Pointer(0.0)},
			&core.JSONField{Name: "payload", MaxSize: 2000000},
			&core.JSONField{Name: "result", MaxSize: 2000000},
			&core.NumberField{Name: "progress_total", OnlyInt: true, Min: types.Pointer(0.0)},
			&core.NumberField{Name: "progress_done", OnlyInt: true, Min: types.Pointer(0.0)},
			&core.NumberField{Name: "attempts", OnlyInt: true, Min: types.Pointer(0.0)},
			&core.NumberField{Name: "max_attempts", OnlyInt: true, Min: types.Pointer(1.0)},
			&core.TextField{Name: "last_error", Max: 4000},
			&core.TextField{Name: "worker_id", Max: 120},
			&core.DateField{Name: "started_at"},
			&core.DateField{Name: "completed_at"},
			&core.DateField{Name: "canceled_at"},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		col.AddIndex("idx_ll_jobs_company_status", false, "`company`, `status`, `created`", "")
		col.AddIndex("idx_ll_jobs_run_kind", false, "`run`, `kind`, `status`", "")
		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("create ll_jobs collection: %w", err)
		}
		return nil
	}, func(txApp core.App) error {
		if col, err := txApp.FindCollectionByNameOrId("ll_jobs"); err == nil && col != nil {
			if err := txApp.Delete(col); err != nil {
				return fmt.Errorf("delete ll_jobs collection: %w", err)
			}
		}
		if runs, err := txApp.FindCollectionByNameOrId("data_migration_runs"); err == nil && runs != nil {
			runs.Fields.RemoveByName("fencing_token")
			if err := txApp.Save(runs); err != nil {
				return fmt.Errorf("remove fencing_token from data_migration_runs: %w", err)
			}
		}
		return nil
	})
}
