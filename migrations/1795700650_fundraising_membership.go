package migrations

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// migration 1795700650 adds Laravel's nonprofit fundraising and membership
// schema: the two company feature toggles and the fund method that the pages
// gate on, the is_donor/is_member contact flags, the invoices.member_id dues
// link, and the donations, grants, grant_recognitions, membership_levels and
// members collections. Official donation receipts stay retired for US-only
// scope (owner decision 2026-11-27).
func init() {
	m.Register(func(txApp core.App) error {
		if err := addFundraisingCompanyFields(txApp); err != nil {
			return err
		}
		if err := addFundraisingContactFields(txApp); err != nil {
			return err
		}
		if err := createFundraisingCollections(txApp); err != nil {
			return err
		}
		if err := addInvoiceMemberLink(txApp); err != nil {
			return err
		}
		return appendFundraisingEditLockResources(txApp)
	}, func(txApp core.App) error {
		if err := removeFundraisingEditLockResources(txApp); err != nil {
			return err
		}
		if err := removeInvoiceMemberLink(txApp); err != nil {
			return err
		}
		if err := dropFundraisingCollections(txApp); err != nil {
			return err
		}
		if err := removeFundraisingContactFields(txApp); err != nil {
			return err
		}
		return removeFundraisingCompanyFields(txApp)
	})
}

func addFundraisingCompanyFields(txApp core.App) error {
	companies, err := txApp.FindCollectionByNameOrId("companies")
	if err != nil {
		return err
	}
	changed := false
	for _, name := range []string{"features_membership", "features_fundraising", "features_funds"} {
		if companies.Fields.GetByName(name) == nil {
			companies.Fields.Add(&core.BoolField{Name: name})
			changed = true
		}
	}
	if companies.Fields.GetByName("contribution_method") == nil {
		companies.Fields.Add(&core.SelectField{
			Name:      "contribution_method",
			Values:    []string{"deferral", "restricted_fund"},
			MaxSelect: 1,
		})
		changed = true
	}
	if changed {
		if err := txApp.Save(companies); err != nil {
			return fmt.Errorf("add fundraising company fields: %w", err)
		}
	}
	return nil
}

func removeFundraisingCompanyFields(txApp core.App) error {
	companies, err := txApp.FindCollectionByNameOrId("companies")
	if err != nil {
		return err
	}
	changed := false
	for _, name := range []string{"features_membership", "features_fundraising", "features_funds", "contribution_method"} {
		if companies.Fields.GetByName(name) != nil {
			companies.Fields.RemoveByName(name)
			changed = true
		}
	}
	if changed {
		if err := txApp.Save(companies); err != nil {
			return fmt.Errorf("remove fundraising company fields: %w", err)
		}
	}
	return nil
}

func addFundraisingContactFields(txApp core.App) error {
	contacts, err := txApp.FindCollectionByNameOrId("contacts")
	if err != nil {
		return err
	}
	changed := false
	for _, name := range []string{"is_donor", "is_member"} {
		if contacts.Fields.GetByName(name) == nil {
			contacts.Fields.Add(&core.BoolField{Name: name})
			changed = true
		}
	}
	if changed {
		if err := txApp.Save(contacts); err != nil {
			return fmt.Errorf("add fundraising contact fields: %w", err)
		}
	}
	return nil
}

func removeFundraisingContactFields(txApp core.App) error {
	contacts, err := txApp.FindCollectionByNameOrId("contacts")
	if err != nil {
		return err
	}
	changed := false
	for _, name := range []string{"is_donor", "is_member"} {
		if contacts.Fields.GetByName(name) != nil {
			contacts.Fields.RemoveByName(name)
			changed = true
		}
	}
	if changed {
		if err := txApp.Save(contacts); err != nil {
			return fmt.Errorf("remove fundraising contact fields: %w", err)
		}
	}
	return nil
}

func createFundraisingCollections(txApp core.App) error {
	companies, err := txApp.FindCollectionByNameOrId("companies")
	if err != nil {
		return err
	}
	contacts, err := txApp.FindCollectionByNameOrId("contacts")
	if err != nil {
		return err
	}
	accounts, err := txApp.FindCollectionByNameOrId("accounts")
	if err != nil {
		return err
	}
	funds, err := txApp.FindCollectionByNameOrId("funds")
	if err != nil {
		return err
	}
	journalEntries, err := txApp.FindCollectionByNameOrId("journal_entries")
	if err != nil {
		return err
	}
	users, err := txApp.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	terms, err := txApp.FindCollectionByNameOrId("payment_terms")
	if err != nil {
		return err
	}
	taxCodes, err := txApp.FindCollectionByNameOrId("tax_codes")
	if err != nil {
		return err
	}
	recurring, err := txApp.FindCollectionByNameOrId("recurring_documents")
	if err != nil {
		return err
	}

	company := singleRelation("company", companies.Id, true)
	company.CascadeDelete = true
	created := &core.AutodateField{Name: "created", OnCreate: true}
	updated := &core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true}

	levels := core.NewBaseCollection("membership_levels")
	levels.Fields.Add(
		publicIDField(),
		company,
		&core.TextField{Name: "name", Required: true, Max: 255},
		centsField("default_dues_cents", false),
		&core.SelectField{Name: "billing_frequency", Required: true, Values: []string{"weekly", "monthly", "quarterly", "semi_annual", "annual"}, MaxSelect: 1},
		singleRelation("revenue_account", accounts.Id, false),
		singleRelation("default_terms", terms.Id, false),
		singleRelation("default_tax_code", taxCodes.Id, false),
		&core.BoolField{Name: "is_active"},
		created,
		updated,
	)
	levels.AddIndex("idx_membership_levels_public_id", true, "`public_id`", "")
	levels.AddIndex("idx_membership_levels_company_name", true, "`company`, `name`", "")
	levels.AddIndex("idx_membership_levels_company_active", false, "`company`, `is_active`", "")
	if err := txApp.Save(levels); err != nil {
		return fmt.Errorf("create membership_levels collection: %w", err)
	}

	members := core.NewBaseCollection("members")
	members.Fields.Add(
		publicIDField(),
		company,
		singleRelation("contact", contacts.Id, true),
		singleRelation("membership_level", levels.Id, false),
		&core.TextField{Name: "member_no", Max: 40},
		&core.TextField{Name: "joined_on", Max: 10, Pattern: isoDatePattern},
		&core.TextField{Name: "started_on", Max: 10, Pattern: isoDatePattern},
		&core.TextField{Name: "expires_on", Max: 10, Pattern: isoDatePattern},
		centsField("dues_cents", false),
		// PocketBase empty numbers read as 0, while Laravel's nullable dues_cents
		// falls back to the level default. The flag preserves the null override.
		&core.BoolField{Name: "has_dues_override"},
		&core.BoolField{Name: "auto_renew"},
		singleRelation("recurring_document", recurring.Id, false),
		&core.DateField{Name: "cancelled_at"},
		&core.TextField{Name: "notes", Max: 2000},
		&core.BoolField{Name: "is_active"},
		&core.TextField{Name: "deleted_at", Max: 40},
		created,
		updated,
	)
	members.AddIndex("idx_members_public_id", true, "`public_id`", "")
	members.AddIndex("idx_members_company_contact", true, "`company`, `contact`", "")
	members.AddIndex("idx_members_company_expires", false, "`company`, `expires_on`", "")
	members.AddIndex("idx_members_company_active", false, "`company`, `is_active`", "")
	if err := txApp.Save(members); err != nil {
		return fmt.Errorf("create members collection: %w", err)
	}

	donations := core.NewBaseCollection("donations")
	donations.Fields.Add(
		publicIDField(),
		company,
		singleRelation("contact", contacts.Id, false),
		&core.TextField{Name: "donation_no", Required: true, Max: 40},
		&core.SelectField{Name: "status", Required: true, Values: []string{"draft", "posted", "void"}, MaxSelect: 1},
		&core.SelectField{Name: "gift_type", Required: true, Values: []string{"cash", "in_kind"}, MaxSelect: 1},
		&core.TextField{Name: "donation_date", Required: true, Max: 10, Pattern: isoDatePattern},
		centsField("amount_cents", false),
		&core.TextField{Name: "currency_code", Max: 3},
		&core.BoolField{Name: "is_restricted"},
		singleRelation("fund", funds.Id, false),
		&core.TextField{Name: "restriction_note", Max: 1000},
		singleRelation("deposit_to_account", accounts.Id, false),
		singleRelation("revenue_account", accounts.Id, false),
		singleRelation("deferred_account", accounts.Id, false),
		singleRelation("journal_entry", journalEntries.Id, false),
		&core.TextField{Name: "notes", Max: 2000},
		&core.DateField{Name: "posted_at"},
		singleRelation("posted_by_user", users.Id, false),
		&core.DateField{Name: "voided_at"},
		singleRelation("voided_by_user", users.Id, false),
		&core.TextField{Name: "deleted_at", Max: 40},
		created,
		updated,
	)
	donations.AddIndex("idx_donations_public_id", true, "`public_id`", "")
	donations.AddIndex("idx_donations_company_no", true, "`company`, `donation_no`", "")
	donations.AddIndex("idx_donations_company_status", false, "`company`, `status`", "")
	donations.AddIndex("idx_donations_company_date", false, "`company`, `donation_date`", "")
	if err := txApp.Save(donations); err != nil {
		return fmt.Errorf("create donations collection: %w", err)
	}

	grants := core.NewBaseCollection("grants")
	grants.Fields.Add(
		publicIDField(),
		company,
		singleRelation("funder_contact", contacts.Id, false),
		&core.TextField{Name: "grant_no", Required: true, Max: 40},
		&core.TextField{Name: "name", Required: true, Max: 255},
		&core.SelectField{Name: "status", Required: true, Values: []string{"draft", "active", "completed", "void"}, MaxSelect: 1},
		centsField("award_amount_cents", false),
		&core.TextField{Name: "currency_code", Max: 3},
		&core.BoolField{Name: "is_restricted"},
		singleRelation("fund", funds.Id, false),
		&core.TextField{Name: "period_start", Max: 10, Pattern: isoDatePattern},
		&core.TextField{Name: "period_end", Max: 10, Pattern: isoDatePattern},
		&core.BoolField{Name: "receivable_on_award"},
		singleRelation("deposit_to_account", accounts.Id, false),
		singleRelation("deferred_account", accounts.Id, false),
		singleRelation("revenue_account", accounts.Id, false),
		&core.SelectField{Name: "recognition_method", Required: true, Values: []string{"manual", "straight_line"}, MaxSelect: 1},
		centsField("recognized_to_date_cents", false),
		singleRelation("award_journal_entry", journalEntries.Id, false),
		&core.TextField{Name: "notes", Max: 2000},
		&core.DateField{Name: "posted_at"},
		singleRelation("posted_by_user", users.Id, false),
		&core.DateField{Name: "voided_at"},
		singleRelation("voided_by_user", users.Id, false),
		&core.TextField{Name: "deleted_at", Max: 40},
		created,
		updated,
	)
	grants.AddIndex("idx_grants_public_id", true, "`public_id`", "")
	grants.AddIndex("idx_grants_company_no", true, "`company`, `grant_no`", "")
	grants.AddIndex("idx_grants_company_status", false, "`company`, `status`", "")
	if err := txApp.Save(grants); err != nil {
		return fmt.Errorf("create grants collection: %w", err)
	}

	recognitions := core.NewBaseCollection("grant_recognitions")
	grant := singleRelation("grant", grants.Id, true)
	grant.CascadeDelete = true
	recognitions.Fields.Add(
		publicIDField(),
		company,
		grant,
		&core.TextField{Name: "recognition_date", Required: true, Max: 10, Pattern: isoDatePattern},
		centsField("amount_cents", false),
		&core.TextField{Name: "memo", Max: 2000},
		singleRelation("journal_entry", journalEntries.Id, false),
		&core.DateField{Name: "voided_at"},
		created,
		updated,
	)
	recognitions.AddIndex("idx_grant_recognitions_public_id", true, "`public_id`", "")
	recognitions.AddIndex("idx_grant_recognitions_company_grant", false, "`company`, `grant`", "")
	if err := txApp.Save(recognitions); err != nil {
		return fmt.Errorf("create grant_recognitions collection: %w", err)
	}
	return nil
}

func dropFundraisingCollections(txApp core.App) error {
	for _, name := range []string{"grant_recognitions", "grants", "donations", "members", "membership_levels"} {
		col, err := txApp.FindCollectionByNameOrId(name)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if err := txApp.Delete(col); err != nil {
			return fmt.Errorf("drop %s collection: %w", name, err)
		}
	}
	return nil
}

func addInvoiceMemberLink(txApp core.App) error {
	invoices, err := txApp.FindCollectionByNameOrId("invoices")
	if err != nil {
		return err
	}
	if invoices.Fields.GetByName("member") != nil {
		return nil
	}
	members, err := txApp.FindCollectionByNameOrId("members")
	if err != nil {
		return err
	}
	invoices.Fields.Add(singleRelation("member", members.Id, false))
	invoices.AddIndex("idx_invoices_company_member", false, "`company`, `member`", "")
	if err := txApp.Save(invoices); err != nil {
		return fmt.Errorf("add invoices.member: %w", err)
	}
	return nil
}

func removeInvoiceMemberLink(txApp core.App) error {
	invoices, err := txApp.FindCollectionByNameOrId("invoices")
	if err != nil {
		return err
	}
	if invoices.Fields.GetByName("member") == nil {
		return nil
	}
	invoices.RemoveIndex("idx_invoices_company_member")
	invoices.Fields.RemoveByName("member")
	if err := txApp.Save(invoices); err != nil {
		return fmt.Errorf("remove invoices.member: %w", err)
	}
	return nil
}

var fundraisingEditLockResources = []string{"donations", "grants", "members", "membership_levels"}

func appendFundraisingEditLockResources(txApp core.App) error {
	current, err := editLockResourceValues(txApp)
	if err != nil {
		return err
	}
	next := slices.Clone(current)
	changed := false
	for _, resource := range fundraisingEditLockResources {
		if !slices.Contains(next, resource) {
			next = append(next, resource)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return setEditLockResources(txApp, next)
}

func removeFundraisingEditLockResources(txApp core.App) error {
	current, err := editLockResourceValues(txApp)
	if err != nil {
		return err
	}
	for _, resource := range fundraisingEditLockResources {
		if err := deleteEditLocksForResource(txApp, resource); err != nil {
			return err
		}
	}
	next := slices.DeleteFunc(slices.Clone(current), func(value string) bool {
		return slices.Contains(fundraisingEditLockResources, value)
	})
	return setEditLockResources(txApp, next)
}
