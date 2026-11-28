package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		movements, err := app.FindCollectionByNameOrId("stock_movements")
		if err != nil {
			return err
		}
		movements.Fields.Add(singleRelation("reversal_of_movement", movements.Id, false))
		movements.AddIndex("idx_stock_movements_reversal", true, "reversal_of_movement", "reversal_of_movement != ''")
		return app.Save(movements)
	}, func(app core.App) error {
		movements, err := app.FindCollectionByNameOrId("stock_movements")
		if err != nil {
			return err
		}
		movements.RemoveIndex("idx_stock_movements_reversal")
		movements.Fields.RemoveByName("reversal_of_movement")
		return app.Save(movements)
	})
}
