package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// companyLogoMaxBytes matches Laravel's max:2048 image rule (2 MiB).
const companyLogoMaxBytes = 2 * 1024 * 1024

// Company branding columns mirror app/Models/Company.php. Both logo uploads are
// protected file fields: PocketBase never serves them from /api/files, and the
// staff branding route streams them after a live company membership check.
var companyBrandingTextFields = []struct {
	name string
	max  int
}{
	{"brand_name", 255},
	{"brand_initials", 4},
	{"brand_text_color", 7},
	{"brand_background_color", 7},
}

func init() {
	m.Register(func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		for _, field := range companyBrandingTextFields {
			if col.Fields.GetByName(field.name) == nil {
				col.Fields.Add(&core.TextField{Name: field.name, Max: field.max})
			}
		}
		if col.Fields.GetByName("document_logo_max_height") == nil {
			col.Fields.Add(&core.NumberField{Name: "document_logo_max_height", OnlyInt: true})
		}
		// The existing Go PDF renderer reads settings.document_logo as a base64
		// data URI (Laravel builds the same URI from the logo disk). A 2 MiB
		// upload is ~2.7 MiB encoded, so the JSON document needs room above the
		// original 256 KiB settings limit.
		if settings, ok := col.Fields.GetByName("settings").(*core.JSONField); ok && settings != nil {
			settings.MaxSize = 4 * 1024 * 1024
		}
		for _, name := range []string{"logo", "document_logo"} {
			if col.Fields.GetByName(name) == nil {
				col.Fields.Add(&core.FileField{
					Name:      name,
					MaxSelect: 1,
					MaxSize:   companyLogoMaxBytes,
					Protected: true,
				})
			}
		}
		return app.Save(col)
	}, func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("companies")
		if err != nil {
			return err
		}
		for _, name := range []string{"brand_name", "brand_initials", "brand_text_color", "brand_background_color", "document_logo_max_height", "logo", "document_logo"} {
			if col.Fields.GetByName(name) != nil {
				col.Fields.RemoveByName(name)
			}
		}
		if settings, ok := col.Fields.GetByName("settings").(*core.JSONField); ok && settings != nil {
			settings.MaxSize = 262144
		}
		return app.Save(col)
	})
}
