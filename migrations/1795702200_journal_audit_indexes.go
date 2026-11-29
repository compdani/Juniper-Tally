package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// The payload is part of the immutable hash input. Expression indexes make
// historical journal references searchable without rewriting audited rows.
func init() {
	indexes := []struct {
		name string
		expr string
	}{
		{"idx_audit_journal_resource", "company, resource_type, resource_id"},
		{"idx_audit_journal_public", "company, json_extract(payload, '$.journal_id')"},
		{"idx_audit_journal_entry", "company, json_extract(payload, '$.journal_entry_id')"},
		{"idx_audit_journal_after", "company, json_extract(payload, '$.journal_after.entry.record_id')"},
	}
	m.Register(func(app core.App) error {
		for _, index := range indexes {
			if _, err := app.DB().NewQuery("CREATE INDEX " + index.name + " ON ll_audit_rows (" + index.expr + ")").Execute(); err != nil {
				return err
			}
		}
		return nil
	}, func(app core.App) error {
		for _, index := range indexes {
			if _, err := app.DB().NewQuery("DROP INDEX IF EXISTS " + index.name).Execute(); err != nil {
				return err
			}
		}
		return nil
	})
}
