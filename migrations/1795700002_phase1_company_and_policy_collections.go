package migrations

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Company roles and sections sourced from app/Enums/CompanyRole.php and
// app/Enums/Section.php in the LineLedger Laravel baseline.
var (
	companyRoles = []string{
		"owner",
		"admin",
		"accountant",
		"custom",
	}

	assignableCompanyRoles = []string{
		"admin",
		"accountant",
		"custom",
	}

	companySections = []string{
		"customers",
		"vendors",
		"employees",
		"payroll",
		"inventory",
		"accounting",
		"banking",
		"inbox",
		"fundraising",
		"reports",
		"lists",
		"documents",
		"settings",
	}
)

func init() {
	m.Register(func(txApp core.App) error {
		users, err := txApp.FindCollectionByNameOrId("users")
		if err != nil {
			return fmt.Errorf("find users collection: %w", err)
		}

		companies, err := createCompaniesCollection(txApp)
		if err != nil {
			return fmt.Errorf("create companies collection: %w", err)
		}

		if err := createCompanyMembersCollection(txApp, companies, users); err != nil {
			return fmt.Errorf("create company_members collection: %w", err)
		}

		if err := createUserPreferencesCollection(txApp, companies, users); err != nil {
			return fmt.Errorf("create user_preferences collection: %w", err)
		}

		return nil
	}, func(txApp core.App) error {
		for _, name := range []string{"user_preferences", "company_members", "companies"} {
			if col, err := txApp.FindCollectionByNameOrId(name); err == nil && col != nil {
				if err := txApp.Delete(col); err != nil {
					return fmt.Errorf("delete %s collection: %w", name, err)
				}
			}
		}

		return nil
	})
}

func createCompaniesCollection(txApp core.App) (*core.Collection, error) {
	minMonth := float64(1)
	maxMonth := float64(12)

	col := core.NewBaseCollection("companies")
	// All API rules remain locked (nil) by default until an explicit access manifest
	// projection is defined in item 13.
	col.Fields.Add(
		&core.TextField{
			Name:     "name",
			Required: true,
			Max:      255,
		},
		&core.TextField{
			Name:     "slug",
			Required: true,
			Max:      120,
			Pattern:  `^[a-z0-9]+(?:-[a-z0-9]+)*$`,
		},
		&core.BoolField{
			Name: "active",
		},
		&core.DateField{
			Name: "deleted_at",
		},
		&core.TextField{
			Name: "address_country",
			Max:  8,
		},
		&core.TextField{
			Name: "address_region",
			Max:  64,
		},
		&core.TextField{
			Name: "currency_code",
			Max:  3,
		},
		&core.NumberField{
			Name:     "fiscal_year_start_month",
			Required: true,
			OnlyInt:  true,
			Min:      &minMonth,
			Max:      &maxMonth,
		},
		&core.TextField{
			Name: "timezone",
			Max:  100,
		},
		&core.SelectField{
			Name:      "locale",
			Values:    supportedLocales,
			MaxSelect: 1,
		},
		&core.TextField{
			Name: "organization_type",
			Max:  64,
		},
		&core.DateField{
			Name: "setup_completed_at",
		},
		&core.AutodateField{
			Name:     "created",
			OnCreate: true,
		},
		&core.AutodateField{
			Name:     "updated",
			OnCreate: true,
			OnUpdate: true,
		},
	)

	col.AddIndex("idx_companies_slug", true, "`slug`", "")
	col.AddIndex("idx_companies_active_deleted", false, "`active`, `deleted_at`", "")

	if err := txApp.Save(col); err != nil {
		return nil, err
	}

	return col, nil
}

func createCompanyMembersCollection(txApp core.App, companies, users *core.Collection) error {
	col := core.NewBaseCollection("company_members")
	// Membership records remain locked (nil) — server-controlled only (plan items 11 & 13).
	col.Fields.Add(
		&core.RelationField{
			Name:         "company",
			CollectionId: companies.Id,
			Required:     true,
			MaxSelect:    1,
		},
		&core.RelationField{
			Name:         "user",
			CollectionId: users.Id,
			Required:     true,
			MaxSelect:    1,
		},
		&core.SelectField{
			Name:      "role",
			Values:    companyRoles,
			Required:  true,
			MaxSelect: 1,
		},
		&core.SelectField{
			Name:      "sections",
			Values:    companySections,
			Required:  false,
			MaxSelect: len(companySections),
		},
		&core.BoolField{
			Name: "active",
		},
		&core.DateField{
			Name: "revoked_at",
		},
		&core.AutodateField{
			Name:     "created",
			OnCreate: true,
		},
		&core.AutodateField{
			Name:     "updated",
			OnCreate: true,
			OnUpdate: true,
		},
	)

	col.AddIndex("idx_company_members_company_user", true, "`company`, `user`", "")
	col.AddIndex("idx_company_members_user_active", false, "`user`, `active`", "")

	return txApp.Save(col)
}

func createUserPreferencesCollection(txApp core.App, companies, users *core.Collection) error {
	col := core.NewBaseCollection("user_preferences")
	// Locked (nil) by default; native self-owned preference rules and field allowlists
	// are explicitly published in item 13 alongside the access policy manifest.
	col.Fields.Add(
		&core.RelationField{
			Name:         "user",
			CollectionId: users.Id,
			Required:     true,
			MaxSelect:    1,
		},
		&core.RelationField{
			Name:         "company",
			CollectionId: companies.Id,
			Required:     false,
			MaxSelect:    1,
		},
		&core.TextField{
			Name:     "pref_key",
			Required: true,
			Max:      120,
		},
		&core.JSONField{
			Name:    "value",
			MaxSize: 65536,
		},
		&core.AutodateField{
			Name:     "created",
			OnCreate: true,
		},
		&core.AutodateField{
			Name:     "updated",
			OnCreate: true,
			OnUpdate: true,
		},
	)

	col.AddIndex("idx_user_preferences_user_company_key", true, "`user`, `company`, `pref_key`", "")

	return txApp.Save(col)
}
