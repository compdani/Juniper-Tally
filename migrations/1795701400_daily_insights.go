package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// 1795701400 ports Laravel's daily "Did you know?" insights
// (2026_06_12_000000_create_daily_insights_table.php and
// 2026_09_03_000001_add_show_daily_insights_to_users_table.php) plus the
// per-user dashboard preference. One insight per company per company-local
// calendar day; the unique index is also the generator's idempotency backstop.
func init() {
	m.Register(createDailyInsights, dropDailyInsights)
}

func createDailyInsights(app core.App) error {
	companies, err := app.FindCollectionByNameOrId("companies")
	if err != nil {
		return err
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}

	if users.Fields.GetByName("show_daily_insights") == nil {
		users.Fields.Add(&core.SelectField{
			Name:      "show_daily_insights",
			Values:    []string{"true", "false"},
			MaxSelect: 1,
		})
		if err := app.Save(users); err != nil {
			return err
		}
		// Laravel's column default is true; an empty select reads as true in
		// appearanceFromUser-style code, but backfill so the stored value is
		// explicit for every existing account.
		if _, err := app.DB().NewQuery(
			"UPDATE users SET show_daily_insights = 'true' WHERE show_daily_insights = '' OR show_daily_insights IS NULL",
		).Execute(); err != nil {
			return err
		}
	}

	col := core.NewBaseCollection("daily_insights")
	col.Fields.Add(
		singleRelation("company", companies.Id, true),
		&core.TextField{Name: "insight_date", Required: true, Max: 10, Pattern: isoDatePattern},
		&core.TextField{Name: "type", Required: true, Max: 60},
		&core.SelectField{Name: "source", Required: true, Values: []string{"ai", "template"}, MaxSelect: 1},
		&core.TextField{Name: "headline", Required: true, Max: 160},
		&core.TextField{Name: "body", Required: true, Max: longTextMax},
		&core.JSONField{Name: "facts", MaxSize: jsonPayloadMax},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_daily_insights_company_date", true, "`company`, `insight_date`", "")
	return app.Save(col)
}

func dropDailyInsights(app core.App) error {
	if err := deleteCollectionIfPresent(app, "daily_insights"); err != nil {
		return err
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return nil
	}
	if users.Fields.GetByName("show_daily_insights") != nil {
		users.Fields.RemoveByName("show_daily_insights")
		return app.Save(users)
	}
	return nil
}
