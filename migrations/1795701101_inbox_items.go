package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// inboxItemSources and inboxItemStatuses mirror App\Enums\InboxItemSource and
// App\Enums\InboxItemStatus.
var (
	inboxItemSources  = []string{"upload", "email"}
	inboxItemStatuses = []string{"pending", "processing", "needs_review", "promoted", "dismissed", "failed"}
)

func init() {
	m.Register(createInboxItems, dropInboxItems)
}

func createInboxItems(app core.App) error {
	companies, err := app.FindCollectionByNameOrId("companies")
	if err != nil {
		return err
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	attachments, err := app.FindCollectionByNameOrId("attachments")
	if err != nil {
		return err
	}
	contacts, err := app.FindCollectionByNameOrId("contacts")
	if err != nil {
		return err
	}

	col := core.NewBaseCollection("inbox_items")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		&core.SelectField{Name: "source", Values: inboxItemSources, Required: true, MaxSelect: 1},
		&core.SelectField{Name: "status", Values: inboxItemStatuses, Required: true, MaxSelect: 1},
		singleRelation("attachment", attachments.Id, false),
		&core.TextField{Name: "original_filename", Max: 255},
		&core.TextField{Name: "mime", Max: 120},
		&core.TextField{Name: "sender_email", Max: 255},
		&core.JSONField{Name: "extracted", MaxSize: 1048576},
		singleRelation("suggested_contact", contacts.Id, false),
		&core.TextField{Name: "suggested_document_type", Max: 40},
		&core.TextField{Name: "promoted_document_type", Max: 40},
		&core.NumberField{Name: "promoted_document_id", OnlyInt: true, Min: numberLimit(0), Max: numberLimit(maxSafeNumber)},
		&core.TextField{Name: "ocr_error", Max: 1000},
		singleRelation("created_by_user", users.Id, false),
		&core.DateField{Name: "deleted_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_inbox_items_public_id", true, "`public_id`", "")
	col.AddIndex("idx_inbox_items_company_status", false, "`company`, `status`, `deleted_at`", "")
	col.AddIndex("idx_inbox_items_company_created", false, "`company`, `created`", "")
	if err := app.Save(col); err != nil {
		return err
	}
	return nil
}

func dropInboxItems(app core.App) error {
	return deleteCollectionIfPresent(app, "inbox_items")
}
