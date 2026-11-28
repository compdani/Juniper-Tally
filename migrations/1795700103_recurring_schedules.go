package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		companies, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		terms, err := app.FindCollectionByNameOrId("payment_terms")
		if err != nil {
			return err
		}
		for _, name := range []string{"recurring_documents", "recurring_journal_entries"} {
			col := core.NewBaseCollection(name)
			col.Fields.Add(
				singleRelation("company", companies.Id, true),
				&core.TextField{Name: "name", Max: 255, Required: true},
				&core.SelectField{Name: "frequency", Required: true, Values: []string{"weekly", "monthly", "quarterly", "semi_annual", "annual"}},
				&core.SelectField{Name: "day_anchor", Required: true, Values: []string{"day_of_month", "last_day", "last_business_day"}},
				&core.NumberField{Name: "day_of_month", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(31)},
				&core.TextField{Name: "start_date", Required: true, Max: 10, Pattern: isoDatePattern},
				&core.TextField{Name: "next_run_date", Max: 10, Pattern: isoDatePattern},
				&core.SelectField{Name: "end_type", Required: true, Values: []string{"never", "on_date", "after_occurrences"}},
				&core.TextField{Name: "end_date", Max: 10, Pattern: isoDatePattern},
				&core.NumberField{Name: "max_occurrences", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(maxSafeNumber)},
				&core.NumberField{Name: "occurrences_generated", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(maxSafeNumber)},
				&core.BoolField{Name: "is_active"},
				&core.TextField{Name: "paused_reason", Max: 255},
				&core.DateField{Name: "last_generated_at"},
				&core.JSONField{Name: "template", Required: true, MaxSize: 2000000},
				&core.AutodateField{Name: "created", OnCreate: true},
				&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
			)
			if name == "recurring_documents" {
				col.Fields.Add(
					&core.SelectField{Name: "document_kind", Required: true, Values: []string{"invoice", "bill"}},
					&core.SelectField{Name: "automation_mode", Required: true, Values: []string{"draft", "post", "post_and_email"}},
					singleRelation("terms", terms.Id, false),
				)
			}
			col.AddIndex("idx_"+name+"_due", false, "company, is_active, next_run_date", "")
			if err := app.Save(col); err != nil {
				return err
			}
		}
		for _, link := range recurringTargets {
			if err := changeRecurringLink(app, link, true); err != nil {
				return err
			}
		}
		return nil
	}, func(app core.App) error {
		for _, link := range recurringTargets {
			if err := changeRecurringLink(app, link, false); err != nil {
				return err
			}
		}
		for _, name := range []string{"recurring_documents", "recurring_journal_entries"} {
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

type recurringTarget struct {
	name, field, parent string
}

var recurringTargets = []recurringTarget{
	{"invoices", "recurring_document", "recurring_documents"},
	{"bills", "recurring_document", "recurring_documents"},
	{"journal_entries", "recurring_journal_entry", "recurring_journal_entries"},
}

func changeRecurringLink(app core.App, link recurringTarget, up bool) error {
	col, err := app.FindCollectionByNameOrId(link.name)
	if err != nil {
		return err
	}
	index := "idx_" + link.name + "_recurring_source"
	if up {
		parent, err := app.FindCollectionByNameOrId(link.parent)
		if err != nil {
			return err
		}
		col.Fields.Add(singleRelation(link.field, parent.Id, false))
		col.AddIndex(index, false, "company, "+link.field, "")
	} else {
		col.RemoveIndex(index)
		col.Fields.RemoveByName(link.field)
	}
	return app.Save(col)
}
