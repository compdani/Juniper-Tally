package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

var durableWorkFields = []string{"dedupe_hash", "available_at", "lease_deadline", "lease_token", "delivery_started", "delivery_receipt", "terminal_at"}

func init() {
	m.Register(func(app core.App) error {
		for _, name := range []string{"ll_jobs", "ll_outbox"} {
			col, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			col.Fields.GetByName("company").(*core.RelationField).Required = false
			col.Fields.Add(
				&core.TextField{Name: "dedupe_hash", Max: 64},
				&core.DateField{Name: "available_at"},
				&core.DateField{Name: "lease_deadline"},
				&core.TextField{Name: "lease_token", Max: 64},
				&core.BoolField{Name: "delivery_started"},
				&core.TextField{Name: "delivery_receipt", Max: 255},
				&core.DateField{Name: "terminal_at"},
			)
			state := "status"
			if name == "ll_jobs" {
				col.Fields.Add(&core.TextField{Name: "dedupe_key", Max: 255})
				col.AddIndex("idx_ll_jobs_dedupe", true, "dedupe_key", "dedupe_key != ''")
			} else {
				state = "state"
				col.Fields.Add(
					&core.NumberField{Name: "attempts", OnlyInt: true, Min: types.Pointer(0.0)},
					&core.NumberField{Name: "max_attempts", OnlyInt: true, Min: types.Pointer(0.0)},
					&core.TextField{Name: "last_error", Max: 120},
				)
			}
			col.AddIndex("idx_"+name+"_durable_claim", false, "kind, "+state+", available_at, lease_deadline", "dedupe_hash != ''")
			if err := app.Save(col); err != nil {
				return fmt.Errorf("add durable fields to %s: %w", name, err)
			}
		}

		runs := core.NewBaseCollection("ll_job_runs")
		runs.Fields.Add(
			&core.SelectField{Name: "queue", Required: true, Values: []string{"ll_jobs", "ll_outbox"}},
			&core.TextField{Name: "work_id", Required: true, Max: 32},
			&core.TextField{Name: "kind", Required: true, Max: 80},
			&core.TextField{Name: "lease_token", Required: true, Max: 64},
			&core.SelectField{Name: "state", Required: true, Values: []string{"running", "succeeded", "retried", "expired", "failed", "ambiguous"}},
			&core.NumberField{Name: "attempt", Required: true, OnlyInt: true, Min: types.Pointer(1.0)},
			&core.TextField{Name: "last_error", Max: 120},
			&core.DateField{Name: "started_at", Required: true},
			&core.DateField{Name: "finished_at"},
		)
		runs.AddIndex("idx_ll_job_runs_token", true, "lease_token", "")
		runs.AddIndex("idx_ll_job_runs_work", false, "queue, work_id, started_at", "")
		runs.AddIndex("idx_ll_job_runs_failures", false, "state, finished_at", "")
		if err := app.Save(runs); err != nil {
			return err
		}

		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		ingress := core.NewBaseCollection("ll_ingress_events")
		ingress.Fields.Add(
			singleRelation("company", companies.Id, false),
			&core.TextField{Name: "kind", Required: true, Max: 80},
			&core.TextField{Name: "dedupe_key", Required: true, Max: 255},
			&core.TextField{Name: "dedupe_hash", Required: true, Max: 64},
			&core.JSONField{Name: "payload", MaxSize: 2000000},
			&core.AutodateField{Name: "created", OnCreate: true},
		)
		ingress.AddIndex("idx_ll_ingress_events_dedupe", true, "dedupe_key", "")
		return app.Save(ingress)
	}, func(app core.App) error {
		for _, name := range []string{"ll_ingress_events", "ll_job_runs"} {
			col, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			if err := app.Delete(col); err != nil {
				return err
			}
		}
		for _, name := range []string{"ll_jobs", "ll_outbox"} {
			col, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			// Preserve existing QuickBooks jobs and legacy journal event rows.
			if _, err := app.NonconcurrentDB().NewQuery("DELETE FROM " + name + " WHERE dedupe_hash != ''").Execute(); err != nil {
				return err
			}
			col.Fields.GetByName("company").(*core.RelationField).Required = true
			col.RemoveIndex("idx_" + name + "_durable_claim")
			for _, field := range durableWorkFields {
				col.Fields.RemoveByName(field)
			}
			if name == "ll_jobs" {
				col.RemoveIndex("idx_ll_jobs_dedupe")
				col.Fields.RemoveByName("dedupe_key")
			} else {
				for _, field := range []string{"attempts", "max_attempts", "last_error"} {
					col.Fields.RemoveByName(field)
				}
			}
			if err := app.Save(col); err != nil {
				return err
			}
		}
		return nil
	})
}
