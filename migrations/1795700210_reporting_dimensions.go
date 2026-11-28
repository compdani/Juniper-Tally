package migrations

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// dimensionLineCollections are the source-document and GL line collections that
// carry Laravel's class/location/fund reporting dimensions. The fields are
// optional so existing rows and the no-dimension path are unaffected.
var dimensionLineCollections = []string{
	"journal_lines",
	"invoice_lines",
	"bill_lines",
	"cheque_lines",
	"credit_memo_lines",
	"estimate_lines",
	"sales_order_lines",
	"stock_adjustment_lines",
	"deposit_lines",
	"recurring_document_lines",
	"recurring_journal_entry_lines",
	"purchase_order_lines",
	"vendor_credit_lines",
	"expense_lines",
	"sales_receipt_lines",
	"invoice_template_lines",
	"journal_entry_template_lines",
}

// fundLineCollections are the line tables Laravel gives the fund dimension.
// invoice_template_lines carries only class/location in Laravel.
var fundLineCollections = []string{
	"journal_lines",
	"invoice_lines",
	"bill_lines",
	"cheque_lines",
	"credit_memo_lines",
	"estimate_lines",
	"sales_order_lines",
	"stock_adjustment_lines",
	"deposit_lines",
	"recurring_document_lines",
	"recurring_journal_entry_lines",
	"purchase_order_lines",
	"vendor_credit_lines",
	"expense_lines",
	"sales_receipt_lines",
	"journal_entry_template_lines",
	"estimate_lines",
}

func init() {
	m.Register(func(txApp core.App) error {
		if err := createDimensionCollections(txApp); err != nil {
			return err
		}
		if err := addDimensionFieldsToLines(txApp); err != nil {
			return err
		}
		// Keep the select in SupportedResources order on both a fresh install
		// (where estimates is appended later by migration 0301) and an upgraded
		// one (where estimates already exists).
		resources := []string{"classifications", "locations", "funds"}
		current, err := editLockResourceValues(txApp)
		if err != nil {
			return err
		}
		next := append([]string(nil), current...)
		for _, resource := range resources {
			if slices.Contains(next, resource) {
				continue
			}
			at := slices.Index(next, "estimates")
			if at < 0 {
				next = append(next, resource)
			} else {
				next = slices.Insert(next, at, resource)
			}
		}
		return setEditLockResources(txApp, next)
	}, func(txApp core.App) error {
		for _, resource := range []string{"classifications", "locations", "funds"} {
			if err := deleteEditLocksForResource(txApp, resource); err != nil {
				return err
			}
		}
		if err := dropEditLockResources(txApp, []string{"classifications", "locations", "funds"}); err != nil {
			return err
		}
		if err := removeDimensionFieldsFromLines(txApp); err != nil {
			return err
		}
		for _, name := range []string{"funds", "locations", "classifications"} {
			if err := deleteCollectionIfPresent(txApp, name); err != nil {
				return err
			}
		}
		return nil
	})
}

func createDimensionCollections(txApp core.App) error {
	companies, err := txApp.FindCollectionByNameOrId("companies")
	if err != nil {
		return fmt.Errorf("find companies collection: %w", err)
	}

	for _, spec := range []struct {
		name string
	}{
		{"classifications"},
		{"locations"},
	} {
		if _, err := txApp.FindCollectionByNameOrId(spec.name); err == nil {
			continue
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		company := singleRelation("company", companies.Id, true)
		company.CascadeDelete = true
		col := core.NewBaseCollection(spec.name)
		col.Fields.Add(
			publicIDField(),
			company,
			&core.TextField{Name: "name", Required: true, Max: 255},
			&core.BoolField{Name: "is_active"},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		col.AddIndex("idx_"+spec.name+"_public_id", true, "`public_id`", "")
		col.AddIndex("idx_"+spec.name+"_company_name", true, "`company`, `name`", "")
		col.AddIndex("idx_"+spec.name+"_company_active", false, "`company`, `is_active`", "")
		if err := txApp.Save(col); err != nil {
			return fmt.Errorf("create %s collection: %w", spec.name, err)
		}
	}

	if _, err := txApp.FindCollectionByNameOrId("funds"); err == nil {
		return nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	company := singleRelation("company", companies.Id, true)
	company.CascadeDelete = true
	funds := core.NewBaseCollection("funds")
	funds.Fields.Add(
		publicIDField(),
		company,
		&core.TextField{Name: "name", Required: true, Max: 255},
		&core.SelectField{Name: "fund_type", Values: []string{"general", "restricted", "endowment"}, MaxSelect: 1},
		&core.BoolField{Name: "is_default"},
		&core.BoolField{Name: "is_active"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	funds.AddIndex("idx_funds_public_id", true, "`public_id`", "")
	funds.AddIndex("idx_funds_company_name", true, "`company`, `name`", "")
	funds.AddIndex("idx_funds_company_active", false, "`company`, `is_active`", "")
	if err := txApp.Save(funds); err != nil {
		return fmt.Errorf("create funds collection: %w", err)
	}
	return nil
}

func addDimensionFieldsToLines(txApp core.App) error {
	classifications, err := txApp.FindCollectionByNameOrId("classifications")
	if err != nil {
		return err
	}
	locations, err := txApp.FindCollectionByNameOrId("locations")
	if err != nil {
		return err
	}
	funds, err := txApp.FindCollectionByNameOrId("funds")
	if err != nil {
		return err
	}
	fundSet := map[string]bool{}
	for _, name := range fundLineCollections {
		fundSet[name] = true
	}
	for _, name := range dimensionLineCollections {
		col, err := txApp.FindCollectionByNameOrId(name)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		changed := false
		for _, field := range []*core.RelationField{
			singleRelation("class", classifications.Id, false),
			singleRelation("location", locations.Id, false),
		} {
			if col.Fields.GetByName(field.Name) == nil {
				col.Fields.Add(field)
				changed = true
			}
		}
		if fundSet[name] && col.Fields.GetByName("fund") == nil {
			col.Fields.Add(singleRelation("fund", funds.Id, false))
			changed = true
		}
		if changed {
			if err := txApp.Save(col); err != nil {
				return fmt.Errorf("add dimensions to %s: %w", name, err)
			}
		}
	}
	return nil
}

func removeDimensionFieldsFromLines(txApp core.App) error {
	for _, name := range dimensionLineCollections {
		col, err := txApp.FindCollectionByNameOrId(name)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		changed := false
		for _, field := range []string{"class", "location", "fund"} {
			if col.Fields.GetByName(field) != nil {
				col.Fields.RemoveByName(field)
				changed = true
			}
		}
		if changed {
			if err := txApp.Save(col); err != nil {
				return fmt.Errorf("remove dimensions from %s: %w", name, err)
			}
		}
	}
	return nil
}
