package migrations

import (
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
)

// TestUnsetCostingMethodKeepsFIFOForStockHistory runs the migration's update on
// a company that used the old default and has stock, and on one without stock.
func TestUnsetCostingMethodKeepsFIFOForStockHistory(t *testing.T) {
	app, err := tests.NewTestApp(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer app.Cleanup()
	for _, statement := range []string{
		"INSERT INTO companies (id, name, slug, inventory_costing_method) VALUES ('stocked', 'A', 'a', ''), ('empty', 'B', 'b', ''), ('chosen', 'D', 'd', 'weighted_average')",
		"INSERT INTO stock_movements (id, public_id, company) VALUES ('m1', 901, 'stocked'), ('m2', 902, 'chosen')",
	} {
		if _, err := app.DB().NewQuery(statement).Execute(); err != nil {
			t.Fatal(err)
		}
	}
	if err := setUnsetCostingMethods(app); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"stocked": "fifo", "empty": "weighted_average", "chosen": "weighted_average"} {
		if got := costingMethodOf(t, app, id); got != want {
			t.Errorf("%s = %q, want %q", id, got, want)
		}
	}
}

func costingMethodOf(t *testing.T, app core.App, id string) string {
	t.Helper()
	var method string
	if err := app.DB().NewQuery("SELECT inventory_costing_method FROM companies WHERE id = {:id}").
		Bind(dbx.Params{"id": id}).Row(&method); err != nil {
		t.Fatal(err)
	}
	return method
}
