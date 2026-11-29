package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// documentMaxText mirrors Laravel's document folder/file metadata caps.
const documentMaxText = 65536

func init() {
	m.Register(createDocumentFolders, dropDocumentFolders)
}

func createDocumentFolders(app core.App) error {
	companies, err := app.FindCollectionByNameOrId("companies")
	if err != nil {
		return err
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	members, err := app.FindCollectionByNameOrId("company_members")
	if err != nil {
		return err
	}

	col := core.NewBaseCollection("document_folders")
	col.Fields.Add(
		publicIDField(),
		singleRelation("company", companies.Id, true),
		&core.TextField{Name: "name", Required: true, Max: 255},
		&core.JSONField{Name: "viewer_members", MaxSize: documentMaxText},
		singleRelation("created_by_user", users.Id, false),
		singleRelation("created_by_member", members.Id, false),
		&core.DateField{Name: "deleted_at"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	col.AddIndex("idx_document_folders_public_id", true, "`public_id`", "")
	col.AddIndex("idx_document_folders_company", false, "`company`, `deleted_at`", "")
	if err := app.Save(col); err != nil {
		return err
	}
	// The parent relation points at the collection itself, so it is added after
	// the first save has assigned the collection an id.
	col.Fields.Add(&core.RelationField{
		Name:         "parent_folder",
		CollectionId: col.Id,
		MaxSelect:    1,
	})
	if err := app.Save(col); err != nil {
		return err
	}
	return nil
}

func dropDocumentFolders(app core.App) error {
	return deleteCollectionIfPresent(app, "document_folders")
}
