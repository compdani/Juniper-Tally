package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
	"github.com/compdani/lineledger/internal/audit"
)

const sha256HexPattern = `^[0-9a-f]{64}$`

func init() {
	m.Register(func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId(audit.CollectionAuditRows)
		if err != nil {
			return fmt.Errorf("find %s collection: %w", audit.CollectionAuditRows, err)
		}

		// Drop any stale triggers before altering schema or backfilling.
		if err := dropAuditTriggers(txApp); err != nil {
			return err
		}

		// Lock company as a required, non-cascading relation so relation-driven
		// company deletion cannot silently unset company or cascade-delete audit
		// history. Dedicated audited archive/purge is deferred to a later path.
		companyField, ok := col.Fields.GetByName("company").(*core.RelationField)
		if !ok || companyField == nil {
			return fmt.Errorf("%s.company must be a RelationField", audit.CollectionAuditRows)
		}
		companyField.Required = true
		companyField.CascadeDelete = false

		// Phase 1: add chain fields without unique indexes yet so existing
		// pre-0006 dev rows can be backfilled deterministically before enforcing
		// UNIQUE(company, sequence) and UNIQUE(company, row_hash).
		addAuditChainFields(col)
		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("add %s hash-chain fields: %w", audit.CollectionAuditRows, err)
		}

		// Phase 2: deterministically backfill any pre-0006 dev audit rows per
		// company so old and new rows form one unbroken verifiable chain.
		if _, err := audit.BackfillLegacyRows(txApp); err != nil {
			return fmt.Errorf("backfill legacy %s rows: %w", audit.CollectionAuditRows, err)
		}

		// Phase 3: add per-company unique sequence and row_hash indexes.
		col, err = txApp.FindCollectionByNameOrId(audit.CollectionAuditRows)
		if err != nil {
			return fmt.Errorf("reload %s collection for indexes: %w", audit.CollectionAuditRows, err)
		}
		col.AddIndex(audit.IndexCompanySequence, true, "`company`, `sequence`", "")
		col.AddIndex(audit.IndexCompanyRowHash, true, "`company`, `row_hash`", "")
		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("add %s hash-chain indexes: %w", audit.CollectionAuditRows, err)
		}

		// Phase 4: install SQLite immutability and sequential-insert triggers.
		if err := createAuditTriggers(txApp); err != nil {
			return err
		}

		return nil
	}, func(txApp core.App) error {
		// Drop SQLite triggers first so SQLite allows dropping referenced
		// columns cleanly even when ll_audit_rows is populated.
		if err := dropAuditTriggers(txApp); err != nil {
			return err
		}

		col, err := txApp.FindCollectionByNameOrId(audit.CollectionAuditRows)
		if err != nil {
			return fmt.Errorf("find %s collection: %w", audit.CollectionAuditRows, err)
		}

		col.RemoveIndex(audit.IndexCompanySequence)
		col.RemoveIndex(audit.IndexCompanyRowHash)

		for _, name := range []string{
			"sequence",
			"envelope_version",
			"previous_hash",
			"hash_input",
			"row_hash",
		} {
			col.Fields.RemoveByName(name)
		}

		if companyField, ok := col.Fields.GetByName("company").(*core.RelationField); ok && companyField != nil {
			companyField.Required = false
			companyField.CascadeDelete = false
		}

		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("revert %s hash-chain schema: %w", audit.CollectionAuditRows, err)
		}

		return nil
	})
}

func addAuditChainFields(col *core.Collection) {
	if col.Fields.GetByName("sequence") == nil {
		col.Fields.Add(&core.NumberField{
			Name:     "sequence",
			Required: true,
			OnlyInt:  true,
			Min:      numberLimit(1),
			Max:      numberLimit(maxSafeNumber),
		})
	}
	if col.Fields.GetByName("envelope_version") == nil {
		col.Fields.Add(&core.NumberField{
			Name:     "envelope_version",
			Required: true,
			OnlyInt:  true,
			Min:      numberLimit(1),
			Max:      numberLimit(float64(audit.MaxEnvelopeVersion)),
		})
	}
	if col.Fields.GetByName("previous_hash") == nil {
		col.Fields.Add(&core.TextField{
			Name:     "previous_hash",
			Required: true,
			Min:      64,
			Max:      64,
			Pattern:  sha256HexPattern,
		})
	}
	if col.Fields.GetByName("hash_input") == nil {
		col.Fields.Add(&core.TextField{
			Name:     "hash_input",
			Required: true,
			Max:      audit.MaxHashInputBytes,
		})
	}
	if col.Fields.GetByName("row_hash") == nil {
		col.Fields.Add(&core.TextField{
			Name:     "row_hash",
			Required: true,
			Min:      64,
			Max:      64,
			Pattern:  sha256HexPattern,
		})
	}
}

func createAuditTriggers(txApp core.App) error {
	stmts := []struct {
		name string
		sql  string
	}{
		{
			name: audit.TriggerNoUpdate,
			sql: fmt.Sprintf(`
				CREATE TRIGGER IF NOT EXISTS %q
				BEFORE UPDATE ON %q
				BEGIN
					SELECT RAISE(ABORT, 'll_audit_rows is append-only: updates are forbidden');
				END;
			`, audit.TriggerNoUpdate, audit.CollectionAuditRows),
		},
		{
			name: audit.TriggerNoDelete,
			sql: fmt.Sprintf(`
				CREATE TRIGGER IF NOT EXISTS %q
				BEFORE DELETE ON %q
				BEGIN
					SELECT RAISE(ABORT, 'll_audit_rows is append-only: deletes are forbidden');
				END;
			`, audit.TriggerNoDelete, audit.CollectionAuditRows),
		},
		{
			name: audit.TriggerInsertGuard,
			sql: fmt.Sprintf(`
				CREATE TRIGGER IF NOT EXISTS %q
				BEFORE INSERT ON %q
				BEGIN
					SELECT CASE
						WHEN typeof(NEW."company") != 'text' OR length(trim(NEW."company")) = 0
						THEN RAISE(ABORT, 'll_audit_rows requires a non-empty company')
					END;
					SELECT CASE
						WHEN typeof(NEW."sequence") != 'integer' OR NEW."sequence" < 1 OR NEW."sequence" > %d
						THEN RAISE(ABORT, 'll_audit_rows sequence must be a bounded positive integer')
					END;
					SELECT CASE
						WHEN typeof(NEW."envelope_version") != 'integer' OR NEW."envelope_version" < 1 OR NEW."envelope_version" > %d
						THEN RAISE(ABORT, 'll_audit_rows envelope_version must be a bounded positive integer')
					END;
					SELECT CASE
						WHEN typeof(NEW."previous_hash") != 'text' OR length(NEW."previous_hash") != 64 OR NEW."previous_hash" GLOB '*[^0-9a-f]*'
						THEN RAISE(ABORT, 'll_audit_rows previous_hash must be 64 lowercase hex characters')
					END;
					SELECT CASE
						WHEN typeof(NEW."row_hash") != 'text' OR length(NEW."row_hash") != 64 OR NEW."row_hash" GLOB '*[^0-9a-f]*'
						THEN RAISE(ABORT, 'll_audit_rows row_hash must be 64 lowercase hex characters')
					END;
					SELECT CASE
						WHEN typeof(NEW."hash_input") != 'text' OR length(NEW."hash_input") = 0
						THEN RAISE(ABORT, 'll_audit_rows hash_input is required')
					END;
					SELECT CASE
						WHEN NEW."sequence" != COALESCE((SELECT MAX("sequence") FROM %q WHERE "company" = NEW."company"), 0) + 1
						THEN RAISE(ABORT, 'll_audit_rows sequence must increment sequentially per company')
					END;
					SELECT CASE
						WHEN NEW."sequence" = 1 AND NEW."previous_hash" != '%s'
						THEN RAISE(ABORT, 'll_audit_rows sequence 1 must reference the genesis hash')
					END;
					SELECT CASE
						WHEN NEW."sequence" > 1 AND NEW."previous_hash" != COALESCE(
							(SELECT "row_hash" FROM %q WHERE "company" = NEW."company" AND "sequence" = NEW."sequence" - 1),
							''
						)
						THEN RAISE(ABORT, 'll_audit_rows previous_hash must match the prior row_hash for the company')
					END;
				END;
			`,
				audit.TriggerInsertGuard,
				audit.CollectionAuditRows,
				audit.MaxSafeInt,
				audit.MaxEnvelopeVersion,
				audit.CollectionAuditRows,
				audit.GenesisHash,
				audit.CollectionAuditRows,
			),
		},
	}

	for _, stmt := range stmts {
		if _, err := txApp.DB().NewQuery(stmt.sql).Execute(); err != nil {
			return fmt.Errorf("create trigger %s: %w", stmt.name, err)
		}
	}
	return nil
}

func dropAuditTriggers(txApp core.App) error {
	for _, name := range []string{
		audit.TriggerInsertGuard,
		audit.TriggerNoDelete,
		audit.TriggerNoUpdate,
	} {
		if _, err := txApp.DB().NewQuery(fmt.Sprintf(`DROP TRIGGER IF EXISTS %q`, name)).Execute(); err != nil {
			return fmt.Errorf("drop trigger %s: %w", name, err)
		}
	}
	return nil
}
