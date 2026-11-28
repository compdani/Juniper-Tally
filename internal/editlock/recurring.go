package editlock

import (
	"errors"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
)

// authorizeRecurringDocumentRecord narrows the shared recurring-document
// resource to the section that owns the stored document kind. An invoice
// schedule needs the customers section; a bill schedule needs vendors. A
// member who can only open the other kind gets the same not-found error as a
// foreign record.
func authorizeRecurringDocumentRecord(app core.App, companyID string, membership *core.Record, recordID string) error {
	rec, err := app.FindRecordById(ResourceRecurringDocuments, recordID)
	if err != nil {
		if errors.Is(err, sqlErrNoRows) {
			return access.ErrCrossTenantRecord
		}
		return err
	}
	if rec.GetString("company") != companyID || rec.GetString("deleted_at") != "" {
		return access.ErrCrossTenantRecord
	}
	section := auth.SectionCustomers
	if rec.GetString("document_kind") == "bill" {
		section = auth.SectionVendors
	}
	if !auth.CanAccessSection(membership, section) {
		return access.ErrCrossTenantRecord
	}
	company, err := app.FindRecordById(auth.CollectionCompanies, companyID)
	if err != nil {
		if errors.Is(err, sqlErrNoRows) {
			return access.ErrCrossTenantRecord
		}
		return err
	}
	enabled, err := access.SectionEnabled(app, company, section)
	if err != nil {
		return err
	}
	if !enabled {
		return access.ErrSectionDisabled
	}
	return nil
}

// recurringDocumentSectionPermitted is the membership-only check used on
// heartbeat. It does not report a live lease for a member who lost the
// section the stored schedule kind needs.
func recurringDocumentSectionPermitted(app core.App, companyID string, membership *core.Record, recordID string) bool {
	rec, err := app.FindRecordById(ResourceRecurringDocuments, recordID)
	if err != nil || rec.GetString("company") != companyID || rec.GetString("deleted_at") != "" {
		return false
	}
	section := auth.SectionCustomers
	if rec.GetString("document_kind") == "bill" {
		section = auth.SectionVendors
	}
	return auth.CanAccessSection(membership, section)
}
