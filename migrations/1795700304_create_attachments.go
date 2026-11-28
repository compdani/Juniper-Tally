package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// attachmentMaxBytes matches Laravel's AttachmentService::MAX_KILOBYTES
// (10 MiB). The file field stays protected so PocketBase never serves the
// bytes from /api/files; downloads go through the tenant-authorized staff
// route in internal/web/attachments.go.
const attachmentMaxBytes = 10 * 1024 * 1024

func init() {
	m.Register(createAttachments, dropAttachments)
}

func createAttachments(app core.App) error {
	companies, err := app.FindCollectionByNameOrId("companies")
	if err != nil {
		return err
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}

	company := singleRelation("company", companies.Id, true)
	company.CascadeDelete = true
	col := core.NewBaseCollection("attachments")
	col.Fields.Add(
		company,
		&core.TextField{Name: "attachable_type", Required: true, Max: 40},
		&core.NumberField{
			Name:     "attachable_id",
			Required: true,
			OnlyInt:  true,
			Min:      numberLimit(1),
			Max:      numberLimit(maxSafeNumber),
		},
		&core.TextField{Name: "disk", Max: 20},
		&core.FileField{
			Name:      "file",
			MaxSelect: 1,
			MaxSize:   attachmentMaxBytes,
			Protected: true,
		},
		&core.TextField{Name: "original_filename", Required: true, Max: 255},
		&core.TextField{Name: "description", Max: 500},
		&core.TextField{Name: "mime_type", Required: true, Max: 120},
		&core.NumberField{
			Name:     "size_bytes",
			Required: true,
			OnlyInt:  true,
			Min:      numberLimit(0),
			Max:      numberLimit(maxSafeNumber),
		},
		singleRelation("uploaded_by", users.Id, false),
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_attachments_company", false, "`company`", "")
	col.AddIndex("idx_attachments_company_type_document", false, "`company`, `attachable_type`, `attachable_id`", "")
	// Every native CRUD rule stays nil: attachments are reachable only through
	// the staff routes, which check the document's section on each request.
	return app.Save(col)
}

func dropAttachments(app core.App) error {
	return deleteCollectionIfPresent(app, "attachments")
}
