package apiv1

import (
	"database/sql"
	"errors"
	"net/http"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// clearableDefaultReferences are the optional same-company pointers that only
// seed new work (a contact's default terms, an item's default tax code, a bank
// line's suggestion). PocketBase clears them when the master record goes,
// matching Laravel's nullOnDelete on those columns. Every other reference —
// documents, lines, journal lines, payments, budgets, templates — blocks the
// delete, so history never silently loses its tax code, class, location, fund,
// terms or payment method.
var clearableDefaultReferences = map[string]map[string]bool{
	"accounts":             {"default_tax_code": true},
	"contacts":             {"default_terms": true, "default_tax_code": true, "preferred_payment_method": true},
	"items":                {"default_tax_code": true, "default_secondary_tax_code": true},
	"membership_levels":    {"default_terms": true, "default_tax_code": true},
	"bank_statement_lines": {"suggested_tax_code": true, "suggested_secondary_tax_code": true},
}

// checkDeleteReferences refuses the delete while any record still references
// the master record, except the clearable default pointers above within the
// record's own company.
func checkDeleteReferences(app core.App, record *core.Record, conflictMessage string) error {
	refs, err := app.FindCollectionReferences(record.Collection())
	if err != nil {
		return err
	}
	for col, fields := range refs {
		if col.IsView() {
			continue
		}
		for _, field := range fields {
			relation := field.(*core.RelationField)
			params := dbx.Params{"record": record.Id}
			filter := relation.Name + " = {:record}"
			switch {
			case relation.IsMultiple():
				filter = relation.Name + " ?= {:record}"
			case !relation.Required && !relation.CascadeDelete && col.Fields.GetByName("company") != nil &&
				clearableDefaultReferences[col.Name][relation.Name]:
				filter += " && company != {:company}"
				params["company"] = record.GetString("company")
			}
			_, err := app.FindFirstRecordByFilter(col.Name, filter, params)
			if err == nil {
				return &clientError{http.StatusConflict, conflictMessage}
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
	}
	return nil
}
