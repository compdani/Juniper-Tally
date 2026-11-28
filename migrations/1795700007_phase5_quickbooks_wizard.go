package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

const quickBooksUploadMaxBytes int64 = 50 << 20

var (
	dataMigrationModes = []string{
		"opening_balance",
		"full_history",
	}

	dataMigrationStatuses = []string{
		"in_progress",
		"completed",
		"abandoned",
	}

	dataMigrationSourceFormats = []string{
		"csv",
		"iif",
	}
)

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

		runs, err := createDataMigrationRunsCollection(txApp, companies)
		if err != nil {
			return err
		}
		if err := createQuickBooksUploadsCollection(txApp, companies, runs, users); err != nil {
			return err
		}
		return nil
	}, func(txApp core.App) error {
		for _, name := range []string{
			"ll_quickbooks_uploads",
			"data_migration_runs",
		} {
			if col, err := txApp.FindCollectionByNameOrId(name); err == nil && col != nil {
				if err := txApp.Delete(col); err != nil {
					return fmt.Errorf("delete %s collection: %w", name, err)
				}
			}
		}
		return nil
	})
}

func createDataMigrationRunsCollection(txApp core.App, companies *core.Collection) (*core.Collection, error) {
	col := core.NewBaseCollection("data_migration_runs")
	// All API rules remain locked (nil); wizard transitions run exclusively in Go.
	col.Fields.Add(
		singleRelation("company", companies.Id, true),
		&core.SelectField{Name: "mode", Values: dataMigrationModes, Required: true, MaxSelect: 1},
		&core.SelectField{Name: "status", Values: dataMigrationStatuses, Required: true, MaxSelect: 1},
		&core.TextField{Name: "conversion_date", Max: 10, Pattern: isoDatePattern},
		&core.TextField{Name: "history_start_date", Max: 10, Pattern: isoDatePattern},
		&core.NumberField{
			Name:     "current_step",
			Required: true,
			OnlyInt:  true,
			Min:      numberLimit(1),
			Max:      numberLimit(12),
		},
		&core.NumberField{
			Name:     "revision",
			Required: true,
			OnlyInt:  true,
			Min:      numberLimit(1),
			Max:      numberLimit(maxSafeNumber),
		},
		&core.BoolField{Name: "open_invoices_use_original_date"},
		&core.BoolField{Name: "open_bills_use_original_date"},
		&core.BoolField{Name: "auto_create_accounts"},
		&core.BoolField{Name: "link_contact_names"},
		&core.BoolField{Name: "reconstruct_documents"},
		&core.SelectField{Name: "source_format", Values: dataMigrationSourceFormats, MaxSelect: 1},
		&core.JSONField{Name: "step_results", MaxSize: jsonPayloadMax},
		&core.DateField{Name: "started_at"},
		&core.DateField{Name: "completed_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_data_migration_runs_company", true, "`company`", "")
	if err := txApp.Save(col); err != nil {
		return nil, fmt.Errorf("create data_migration_runs collection: %w", err)
	}
	return col, nil
}

func createQuickBooksUploadsCollection(txApp core.App, companies, runs, users *core.Collection) error {
	col := core.NewBaseCollection("ll_quickbooks_uploads")
	// All API rules remain locked (nil) and file is Protected=true so staged
	// QuickBooks exports can never be fetched without server-side tenant auth.
	col.Fields.Add(
		singleRelation("company", companies.Id, true),
		singleRelation("run", runs.Id, true),
		&core.TextField{Name: "step", Required: true, Max: 64},
		&core.TextField{Name: "filename", Required: true, Max: 255},
		&core.TextField{Name: "sha256", Required: true, Min: 64, Max: 64, Pattern: `^[0-9a-f]{64}$`},
		&core.NumberField{
			Name:    "size_bytes",
			OnlyInt: true,
			Min:     numberLimit(0),
			Max:     numberLimit(float64(quickBooksUploadMaxBytes)),
		},
		&core.FileField{
			Name:      "file",
			Required:  true,
			MaxSelect: 1,
			MaxSize:   quickBooksUploadMaxBytes,
			Protected: true,
		},
		singleRelation("uploaded_by", users.Id, false),
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_ll_quickbooks_uploads_company_run_step", false, "`company`, `run`, `step`", "")
	if err := txApp.Save(col); err != nil {
		return fmt.Errorf("create ll_quickbooks_uploads collection: %w", err)
	}
	return nil
}
