package migrations

import (
	"database/sql"
	"errors"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// companyChequeCalibrationFields mirror Laravel's per-company cheque print
// alignment offsets (points, 1/72 inch), used instead of the global config.
var companyChequeCalibrationFields = []string{"cheque_offset_x", "cheque_offset_y"}

func init() {
	m.Register(func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		changed := false
		for _, name := range companyChequeCalibrationFields {
			if col.Fields.GetByName(name) != nil {
				continue
			}
			col.Fields.Add(&core.NumberField{
				Name: name,
				Min:  numberLimit(-999),
				Max:  numberLimit(999),
			})
			changed = true
		}
		if !changed {
			return nil
		}
		return txApp.Save(col)
	}, func(txApp core.App) error {
		col, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		for _, name := range companyChequeCalibrationFields {
			col.Fields.RemoveByName(name)
		}
		return txApp.Save(col)
	})
}
