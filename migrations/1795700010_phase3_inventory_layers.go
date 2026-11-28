package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

var (
	stockAdjustmentStatuses = []string{
		"draft",
		"posted",
		"voided",
	}

	stockMovementTypes = []string{
		"in",
		"out",
		"adjustment",
		"void_reversal",
	}

	costingMethods = []string{
		"fifo",
		"weighted_average",
	}
)

func init() {
	m.Register(func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return fmt.Errorf("find companies collection: %w", err)
		}
		items, err := txApp.FindCollectionByNameOrId("items")
		if err != nil {
			return fmt.Errorf("find items collection: %w", err)
		}
		adjustments, err := txApp.FindCollectionByNameOrId("stock_adjustments")
		if err != nil {
			return fmt.Errorf("find stock_adjustments collection: %w", err)
		}

		// Extend companies with costing_method (default FIFO) and stock_adjustments with status/voided_at.
		companies.Fields.Add(
			&core.SelectField{Name: "inventory_costing_method", Values: costingMethods, MaxSelect: 1},
		)
		if err := txApp.Save(companies); err != nil {
			return fmt.Errorf("add inventory_costing_method to companies: %w", err)
		}

		adjustments.Fields.Add(
			&core.SelectField{Name: "status", Values: stockAdjustmentStatuses, MaxSelect: 1},
			&core.DateField{Name: "voided_at"},
		)
		if err := txApp.Save(adjustments); err != nil {
			return fmt.Errorf("add status/voided_at to stock_adjustments: %w", err)
		}

		// stock_layers tracks FIFO cost layers per item.
		layers := core.NewBaseCollection("stock_layers")
		layers.Fields.Add(
			publicIDField(),
			singleRelation("company", companies.Id, true),
			singleRelation("item", items.Id, true),
			&core.TextField{Name: "layer_date", Required: true, Max: 10, Pattern: isoDatePattern},
			&core.TextField{Name: "source_kind", Required: true, Max: 40},
			&core.TextField{Name: "source_id", Required: true, Max: 64},
			&core.TextField{Name: "qty_initial", Required: true, Max: 32, Pattern: decimalQuantityPattern},
			&core.TextField{Name: "qty_remaining", Required: true, Max: 32, Pattern: decimalQuantityPattern},
			centsField("unit_cost_cents", false),
			&core.NumberField{Name: "sequence_order", OnlyInt: true, Min: types.Pointer(0.0)},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		layers.AddIndex("idx_stock_layers_public_id", true, "`public_id`", "")
		layers.AddIndex("idx_stock_layers_company_item_date", false, "`company`, `item`, `layer_date`, `sequence_order`", "")
		if err := txApp.Save(layers); err != nil {
			return fmt.Errorf("create stock_layers collection: %w", err)
		}

		// stock_movements records every signed inventory movement linked to its source document and optional FIFO layer.
		movements := core.NewBaseCollection("stock_movements")
		movements.Fields.Add(
			publicIDField(),
			singleRelation("company", companies.Id, true),
			singleRelation("item", items.Id, true),
			singleRelation("stock_layer", layers.Id, false),
			&core.TextField{Name: "movement_date", Required: true, Max: 10, Pattern: isoDatePattern},
			&core.SelectField{Name: "movement_type", Values: stockMovementTypes, Required: true, MaxSelect: 1},
			&core.TextField{Name: "source_kind", Required: true, Max: 40},
			&core.TextField{Name: "source_id", Required: true, Max: 64},
			&core.TextField{Name: "qty_change", Required: true, Max: 32, Pattern: decimalQuantityPattern},
			centsField("unit_cost_cents", false),
			centsField("value_cents", true),
			&core.NumberField{Name: "sequence_order", OnlyInt: true, Min: types.Pointer(0.0)},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		movements.AddIndex("idx_stock_movements_public_id", true, "`public_id`", "")
		movements.AddIndex("idx_stock_movements_company_item_date", false, "`company`, `item`, `movement_date`, `sequence_order`", "")
		movements.AddIndex("idx_stock_movements_source", false, "`company`, `source_kind`, `source_id`", "")
		if err := txApp.Save(movements); err != nil {
			return fmt.Errorf("create stock_movements collection: %w", err)
		}

		return nil
	}, func(txApp core.App) error {
		for _, name := range []string{"stock_movements", "stock_layers"} {
			if col, err := txApp.FindCollectionByNameOrId(name); err == nil && col != nil {
				if err := txApp.Delete(col); err != nil {
					return fmt.Errorf("delete %s collection: %w", name, err)
				}
			}
		}
		if adjustments, err := txApp.FindCollectionByNameOrId("stock_adjustments"); err == nil && adjustments != nil {
			adjustments.Fields.RemoveByName("status")
			adjustments.Fields.RemoveByName("voided_at")
			if err := txApp.Save(adjustments); err != nil {
				return fmt.Errorf("revert stock_adjustments fields: %w", err)
			}
		}
		if companies, err := txApp.FindCollectionByNameOrId("companies"); err == nil && companies != nil {
			companies.Fields.RemoveByName("inventory_costing_method")
			if err := txApp.Save(companies); err != nil {
				return fmt.Errorf("revert companies inventory_costing_method: %w", err)
			}
		}
		return nil
	})
}
