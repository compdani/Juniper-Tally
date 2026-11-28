package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		company, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		for _, name := range []string{"memorized_report_groups", "memorized_reports", "report_favorites", "report_packages", "report_groups"} {
			col := core.NewBaseCollection(name)
			user := singleRelation("user", users.Id, true)
			user.CascadeDelete = true
			col.Fields.Add(user, &core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true})
			if name == "report_groups" {
				col.Fields.Add(&core.RelationField{Name: "companies", CollectionId: company.Id, MinSelect: 1, MaxSelect: 50})
				col.Fields.Add(&core.TextField{Name: "currency_code", Max: 3, Required: true})
			} else {
				owner := singleRelation("company", company.Id, true)
				owner.CascadeDelete = true
				col.Fields.Add(owner)
				col.AddIndex("idx_"+name+"_owner", false, "company, user", "")
			}
			if name != "report_favorites" {
				col.Fields.Add(&core.TextField{Name: "name", Max: 255, Required: true})
			}
			switch name {
			case "report_favorites":
				col.AddIndex("idx_report_favorites_key", true, "company, user, report_key", "")
				fallthrough
			case "memorized_reports":
				col.Fields.Add(&core.TextField{Name: "report_key", Max: 120, Required: true})
			}
			if name == "memorized_reports" {
				groups, err := app.FindCollectionByNameOrId("memorized_report_groups")
				if err != nil {
					return err
				}
				col.Fields.Add(singleRelation("group", groups.Id, false))
			}
			if name != "report_favorites" && name != "memorized_report_groups" {
				col.Fields.Add(&core.JSONField{Name: "settings", MaxSize: 262144})
			}
			if err := app.Save(col); err != nil {
				return err
			}
		}
		sections := core.NewBaseCollection("report_sections")
		owner := singleRelation("company", company.Id, true)
		owner.CascadeDelete = true
		sections.Fields.Add(owner, &core.SelectField{Name: "statement", Required: true, MaxSelect: 1,
			Values: []string{"income-statement", "balance-sheet", "cash-flow"}}, &core.JSONField{Name: "settings", MaxSize: 262144})
		sections.AddIndex("idx_report_sections_company_statement", true, "company, statement", "")
		return app.Save(sections)
	}, func(app core.App) error {
		for _, name := range []string{"report_sections", "report_groups", "report_packages", "report_favorites", "memorized_reports", "memorized_report_groups"} {
			col, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			if err := app.Delete(col); err != nil {
				return err
			}
		}
		return nil
	})
}
