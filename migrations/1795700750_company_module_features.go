package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// moduleFeatureFields mirrors the companies.features_* module switches that
// Laravel's companies.edit page and setup wizard write. Laravel's migrations
// default the first eight on; classes and locations default off. Existing
// companies are backfilled with every switch on so nothing they can use today
// disappears when the switches start hiding navigation, lists and form fields.
var moduleFeatureFields = []string{
	"features_employees",
	"features_inventory",
	"features_fixed_assets",
	"features_estimates",
	"features_sales_orders",
	"features_purchase_orders",
	"features_recurring_invoices",
	"features_recurring_bills",
	"features_classes",
	"features_locations",
	"features_budgets",
}

func init() {
	m.Register(func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		added := false
		for _, name := range moduleFeatureFields {
			if companies.Fields.GetByName(name) != nil {
				continue
			}
			companies.Fields.Add(&core.BoolField{Name: name})
			added = true
		}
		if !added {
			return nil
		}
		if err := txApp.Save(companies); err != nil {
			return err
		}
		// Every company that existed before this migration could already use all
		// of these modules: the port did not read the flags. Turn them on so the
		// new navigation and form gates remove nothing from an existing tenant.
		_, err = txApp.DB().NewQuery(`UPDATE companies SET
			features_employees = true,
			features_inventory = true,
			features_fixed_assets = true,
			features_estimates = true,
			features_sales_orders = true,
			features_purchase_orders = true,
			features_recurring_invoices = true,
			features_recurring_bills = true,
			features_classes = true,
			features_locations = true,
			features_budgets = true`).Execute()
		return err
	}, func(txApp core.App) error {
		companies, err := txApp.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		changed := false
		for _, name := range moduleFeatureFields {
			if companies.Fields.GetByName(name) == nil {
				continue
			}
			companies.Fields.RemoveByName(name)
			changed = true
		}
		if !changed {
			return nil
		}
		return txApp.Save(companies)
	})
}
