package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		if _, err := app.DB().NewQuery("UPDATE stock_adjustments SET reason = 'recount' WHERE reason = 'count_correction'").Execute(); err != nil {
			return err
		}
		if err := setUnsetCostingMethods(app); err != nil {
			return err
		}
		return setInventoryTypesAndReasons(app,
			[]string{"inventory", "non_inventory", "service", "other_charge", "bundle"},
			[]string{"opening_balance", "shrinkage", "damage", "recount", "write_off", "other"})
	}, func(app core.App) error {
		for _, query := range []string{
			"UPDATE stock_adjustments SET reason = 'count_correction' WHERE reason = 'recount'",
			"UPDATE stock_adjustments SET reason = 'other' WHERE reason = 'write_off'",
			"UPDATE items SET type = 'service' WHERE type = 'other_charge'",
		} {
			if _, err := app.DB().NewQuery(query).Execute(); err != nil {
				return err
			}
		}
		return setInventoryTypesAndReasons(app,
			[]string{"inventory", "non_inventory", "service", "bundle"},
			[]string{"opening_balance", "count_correction", "damage", "shrinkage", "other"})
	})
}

func setInventoryTypesAndReasons(app core.App, itemTypes, reasons []string) error {
	for _, spec := range []struct {
		collection string
		field      string
		values     []string
	}{
		{"items", "type", itemTypes},
		{"stock_adjustments", "reason", reasons},
	} {
		collection, err := app.FindCollectionByNameOrId(spec.collection)
		if err != nil {
			return err
		}
		field, ok := collection.Fields.GetByName(spec.field).(*core.SelectField)
		if !ok {
			return fmt.Errorf("missing %s.%s select field", spec.collection, spec.field)
		}
		field.Values = spec.values
		if err := app.Save(collection); err != nil {
			return err
		}
	}
	return nil
}

// An unset costing method used to mean FIFO and now means Laravel's weighted
// average. A company with stock history keeps what it was costed with, because
// changing it would reprice that stock.
func setUnsetCostingMethods(app core.App) error {
	_, err := app.DB().NewQuery(`UPDATE companies SET inventory_costing_method =
		CASE WHEN EXISTS (SELECT 1 FROM stock_movements m WHERE m.company = companies.id)
			THEN 'fifo' ELSE 'weighted_average' END
		WHERE COALESCE(inventory_costing_method, '') = ''`).Execute()
	return err
}
