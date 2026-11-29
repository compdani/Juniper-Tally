package web

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/editlock"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/maintenance"
)

const recurringDocumentCollection = "recurring_documents"

type recurringDocumentContent struct {
	ContactID       int64                      `json:"contact_id"`
	NewContactName  string                     `json:"new_contact_name,omitempty"`
	Memo            string                     `json:"memo"`
	BillType        string                     `json:"bill_type,omitempty"`
	VendorReference string                     `json:"vendor_reference,omitempty"`
	Lines           []ledger.DocumentLineInput `json:"lines"`
}

type recurringDocumentInput struct {
	recurringScheduleInput
	recurringDocumentContent
	Mode    string `json:"automation_mode"`
	TermsID int64  `json:"terms_id"`
}

type recurringDocumentView struct {
	recurringDocumentInput
	ID          string `json:"id"`
	RecordID    string `json:"record_id"`
	Type        string `json:"document_type"`
	NextRunDate string `json:"next_run_date"`
	Generated   int64  `json:"occurrences_generated"`
	LastRun     string `json:"last_generated_at"`
	PauseReason string `json:"paused_reason"`
	Updated     string `json:"updated"`
}

func RegisterRecurringDocumentRoutes(r *router.Router[*core.RequestEvent], policy *access.Access) {
	const listPath = APIPrefix + "/companies/{slug}/recurring-documents"
	r.GET(listPath, func(e *core.RequestEvent) error {
		return listRecurringDocuments(e, policy)
	})
	const path = APIPrefix + "/companies/{slug}/recurring-documents/{kind}"
	r.GET(path, func(e *core.RequestEvent) error {
		tenant, kind, _, err := authorizeRecurringDocument(e, policy)
		if err != nil {
			return err
		}
		records, err := e.App.FindRecordsByFilter(recurringDocumentCollection,
			"company = {:company} && document_kind = {:kind} && deleted_at = ''", "-is_active,name,id", 0, 0,
			dbx.Params{"company": tenant.Company.Id, "kind": kind})
		if err != nil {
			return recurringDocumentError(e, err)
		}
		out := make([]recurringDocumentView, 0, len(records))
		for _, row := range records {
			view, err := recurringDocumentProjection(e.App, row)
			if err != nil {
				return recurringDocumentError(e, err)
			}
			out = append(out, view)
		}
		return e.JSON(http.StatusOK, map[string]any{"items": out})
	})
	r.GET(path+"/{id}", func(e *core.RequestEvent) error {
		tenant, kind, _, err := authorizeRecurringDocument(e, policy)
		if err != nil {
			return err
		}
		row, err := findRecurringDocument(e.App, tenant.Company.Id, kind, e.Request.PathValue("id"))
		if err != nil {
			return recurringDocumentError(e, err)
		}
		view, err := recurringDocumentProjection(e.App, row)
		if err != nil {
			return recurringDocumentError(e, err)
		}
		return e.JSON(http.StatusOK, view)
	})
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		pattern := path
		if method != http.MethodPost {
			pattern += "/{id}"
		}
		r.Route(method, pattern, func(e *core.RequestEvent) error {
			return writeRecurringDocument(e, policy, method)
		})
	}
	r.GET(path+"/{id}/generated", func(e *core.RequestEvent) error {
		return listRecurringDocumentGenerated(e, policy)
	})
	r.POST(path+"/{id}/generate", func(e *core.RequestEvent) error {
		return generateRecurringDocumentNow(e, policy)
	})
	r.POST(path+"/{id}/pause", func(e *core.RequestEvent) error {
		return setRecurringDocumentActive(e, policy, false)
	})
	r.POST(path+"/{id}/resume", func(e *core.RequestEvent) error {
		return setRecurringDocumentActive(e, policy, true)
	})
}

// listRecurringDocuments is Laravel's single recurring page: invoice and bill
// schedules in one list, active first and then next run date, with an optional
// type filter and 25-row pages. Hidden documents never appear.
func listRecurringDocuments(e *core.RequestEvent, policy *access.Access) error {
	tenant, err := authorizeAnySectionRoute(e, policy, auth.SectionCustomers, auth.SectionVendors)
	if err != nil {
		return err
	}
	query := e.Request.URL.Query()
	filter := "company = {:company} && deleted_at = ''"
	params := dbx.Params{"company": tenant.Company.Id}
	if kind := strings.TrimSpace(query.Get("type")); kind != "" && kind != "all" {
		if kind != "invoice" && kind != "bill" {
			return e.BadRequestError("Choose invoice or bill schedules.", nil)
		}
		filter += " && document_kind = {:kind}"
		params["kind"] = kind
	}
	page := parseListPage(query)
	total, err := countRecordsByFilter(e.App, recurringDocumentCollection, filter, params)
	if err != nil {
		return e.InternalServerError("Couldn't count recurring documents.", err)
	}
	rows, err := e.App.FindRecordsByFilter(recurringDocumentCollection, filter, "-is_active,next_run_date,id", page.Limit, page.Offset, params)
	if err != nil {
		return e.InternalServerError("Couldn't load recurring documents.", err)
	}
	items := make([]recurringDocumentView, 0, len(rows))
	for _, row := range rows {
		item, err := recurringDocumentProjection(e.App, row)
		if err != nil {
			return recurringDocumentError(e, err)
		}
		items = append(items, item)
	}
	return e.JSON(http.StatusOK, map[string]any{"items": items, "meta": paginationMeta(page, total)})
}

func authorizeRecurringDocument(e *core.RequestEvent, policy *access.Access) (*access.AuthorizedTenant, string, auth.Section, error) {
	kind := e.Request.PathValue("kind")
	section := auth.SectionCustomers
	switch kind {
	case "invoice":
	case "bill":
		section = auth.SectionVendors
	default:
		return nil, "", "", e.NotFoundError("The requested recurring document type wasn't found.", nil)
	}
	tenant, err := authorizeSectionRoute(e, policy, section)
	if err != nil {
		return nil, "", "", err
	}
	return tenant, kind, section, nil
}

func recurringDocumentError(e *core.RequestEvent, err error) error {
	switch {
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, maintenance.ErrRecurringNotFound):
		return e.NotFoundError("The requested recurring document wasn't found.", nil)
	case errors.Is(err, maintenance.ErrRecurringPaused), errors.Is(err, maintenance.ErrRecurringOccurrenceExists):
		return e.Error(http.StatusUnprocessableEntity, err.Error(), nil)
	case errors.Is(err, errRecurringDocumentChanged):
		return e.Error(http.StatusConflict, err.Error(), nil)
	default:
		return recurringJournalAPIError(e, err)
	}
}

var errRecurringDocumentChanged = errors.New("this recurring document changed; reload it before saving")

func findRecurringDocument(app core.App, company, kind, id string) (*core.Record, error) {
	return app.FindFirstRecordByFilter(recurringDocumentCollection,
		"company = {:company} && document_kind = {:kind} && id = {:id}", dbx.Params{"company": company, "kind": kind, "id": id})
}

func recurringDocumentProjection(app core.App, row *core.Record) (recurringDocumentView, error) {
	view := recurringDocumentView{
		recurringDocumentInput: recurringDocumentInput{recurringScheduleInput: recurringScheduleProjection(row), Mode: row.GetString("automation_mode")},
		ID:                     row.Id, RecordID: row.Id, Type: row.GetString("document_kind"), NextRunDate: row.GetString("next_run_date"),
		Generated: row.GetInt64("occurrences_generated"), LastRun: row.GetString("last_generated_at"),
		PauseReason: row.GetString("paused_reason"), Updated: row.GetString("updated"),
	}
	if err := json.Unmarshal([]byte(row.GetString("template")), &view.recurringDocumentContent); err != nil {
		return recurringDocumentView{}, err
	}
	if id := row.GetString("terms"); id != "" {
		terms, err := app.FindRecordById("payment_terms", id)
		if err != nil {
			return recurringDocumentView{}, err
		}
		if terms.GetString("company") == row.GetString("company") {
			view.TermsID = terms.GetInt64("public_id")
		}
	}
	return view, nil
}

func writeRecurringDocument(e *core.RequestEvent, policy *access.Access, method string) error {
	tenant, kind, section, err := authorizeRecurringDocument(e, policy)
	if err != nil {
		return err
	}
	var input recurringDocumentInput
	if method != http.MethodDelete {
		if err := decodeStrictJSON(e, &input); err != nil {
			return err
		}
	}
	company := tenant.Company.Id
	var view recurringDocumentView
	err = e.App.RunInTransaction(func(tx core.App) error {
		if _, err := policy.AuthorizeSection(tx, tenant.Principal, tenant.Company.GetString("slug"), section); err != nil {
			return err
		}
		var row *core.Record
		var finish func(core.App) error
		if method == http.MethodPost {
			col, err := tx.FindCollectionByNameOrId(recurringDocumentCollection)
			if err != nil {
				return err
			}
			row = core.NewRecord(col)
			row.Set("company", company)
			row.Set("document_kind", kind)
			row.Set("is_active", true)
		} else {
			var err error
			row, err = findRecurringDocument(tx, company, kind, e.Request.PathValue("id"))
			if err != nil {
				return err
			}
			finish, err = beginStaffActionLease(e, tx, tenant, editlock.ResourceRecurringDocuments, row.Id)
			if err != nil {
				return err
			}
			if method == http.MethodDelete {
				if finish != nil {
					if err := finish(tx); err != nil {
						return err
					}
				}
				return tx.Delete(row)
			}
			if input.ExpectedUpdated != "" && input.ExpectedUpdated != row.GetString("updated") {
				return errRecurringDocumentChanged
			}
		}
		if strings.TrimSpace(input.NewContactName) != "" && method != http.MethodDelete {
			role := "customer"
			if kind == "bill" {
				role = "vendor"
			}
			contact, err := ledger.CreateDocumentContactInTx(tx, tenant, tenant.Principal, input.NewContactName, input.ContactID, role)
			if err != nil {
				return err
			}
			input.ContactID = contact.GetInt64("public_id")
			// The template stores the resolved contact only; keeping the typed
			// name would mint it on every generated document.
			input.NewContactName = ""
		}
		if err := applyRecurringDocumentInput(tx, row, &input); err != nil {
			return err
		}
		if err := tx.Save(row); err != nil {
			return err
		}
		if finish != nil {
			if err := finish(tx); err != nil {
				return err
			}
		}
		var err error
		view, err = recurringDocumentProjection(tx, row)
		return err
	})
	if err != nil {
		return recurringDocumentError(e, err)
	}
	if method == http.MethodDelete {
		return e.NoContent(http.StatusNoContent)
	}
	if method == http.MethodPost {
		return e.JSON(http.StatusCreated, view)
	}
	return e.JSON(http.StatusOK, view)
}

type recurringGeneratedDocument struct {
	ID           int64  `json:"id"`
	DocumentNo   string `json:"document_no"`
	DocumentDate string `json:"document_date"`
	TotalCents   int64  `json:"total_cents"`
	Status       string `json:"status"`
	Path         string `json:"path"`
}

func recurringDocumentRecord(e *core.RequestEvent, tx core.App, tenant *access.AuthorizedTenant) (*core.Record, func(core.App) error, error) {
	kind := e.Request.PathValue("kind")
	row, err := findRecurringDocument(tx, tenant.Company.Id, kind, e.Request.PathValue("id"))
	if err != nil {
		return nil, nil, err
	}
	finish, err := beginStaffActionLease(e, tx, tenant, editlock.ResourceRecurringDocuments, row.Id)
	if err != nil {
		return nil, nil, err
	}
	return row, finish, nil
}

func listRecurringDocumentGenerated(e *core.RequestEvent, policy *access.Access) error {
	tenant, kind, _, err := authorizeRecurringDocument(e, policy)
	if err != nil {
		return err
	}
	row, err := findRecurringDocument(e.App, tenant.Company.Id, kind, e.Request.PathValue("id"))
	if err != nil {
		return recurringDocumentError(e, err)
	}
	collection, dateField, noField := ledger.CollectionInvoices, "invoice_date", "invoice_no"
	if kind == "bill" {
		collection, dateField, noField = ledger.CollectionBills, "bill_date", "bill_no"
	}
	records, err := e.App.FindRecordsByFilter(collection,
		"company = {:company} && recurring_document = {:schedule} && deleted_at = ''",
		"-"+dateField+",-public_id", 50, 0,
		dbx.Params{"company": tenant.Company.Id, "schedule": row.Id})
	if err != nil {
		return e.InternalServerError("Couldn't load generated documents.", err)
	}
	items := make([]recurringGeneratedDocument, 0, len(records))
	for _, record := range records {
		path := "/" + tenant.Company.GetString("slug") + "/sales/invoices/" + strconv.FormatInt(int64(record.GetFloat("public_id")), 10)
		if kind == "bill" {
			if record.GetString("bill_type") == "employee_reimbursement" {
				path = "/" + tenant.Company.GetString("slug") + "/reimbursements/" + strconv.FormatInt(int64(record.GetFloat("public_id")), 10)
			} else {
				path = "/" + tenant.Company.GetString("slug") + "/purchases/bills/" + strconv.FormatInt(int64(record.GetFloat("public_id")), 10)
			}
		}
		items = append(items, recurringGeneratedDocument{
			ID: int64(record.GetFloat("public_id")), DocumentNo: record.GetString(noField),
			DocumentDate: record.GetString(dateField), TotalCents: record.GetInt64("total_cents"),
			Status: record.GetString("status"), Path: path,
		})
	}
	return e.JSON(http.StatusOK, map[string]any{"items": items})
}

func generateRecurringDocumentNow(e *core.RequestEvent, policy *access.Access) error {
	tenant, _, section, err := authorizeRecurringDocument(e, policy)
	if err != nil {
		return err
	}
	var generated maintenance.GeneratedRecurring
	var item recurringDocumentView
	err = e.App.RunInTransaction(func(tx core.App) error {
		if _, err := policy.AuthorizeSection(tx, tenant.Principal, e.Request.PathValue("slug"), section); err != nil {
			return err
		}
		row, finish, err := recurringDocumentRecord(e, tx, tenant)
		if err != nil {
			return err
		}
		generated, err = maintenance.GenerateRecurringOne(e.Request.Context(), tx, tenant.Principal,
			recurringDocumentCollection, row.Id, time.Now())
		if err != nil {
			return err
		}
		if finish != nil {
			if err := finish(tx); err != nil {
				return err
			}
		}
		fresh, err := findRecurringDocument(tx, tenant.Company.Id, row.GetString("document_kind"), row.Id)
		if err != nil {
			return err
		}
		item, err = recurringDocumentProjection(tx, fresh)
		return err
	})
	if err != nil {
		return recurringDocumentError(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"generated": generated, "schedule": item})
}

func setRecurringDocumentActive(e *core.RequestEvent, policy *access.Access, active bool) error {
	tenant, _, section, err := authorizeRecurringDocument(e, policy)
	if err != nil {
		return err
	}
	var item recurringDocumentView
	err = e.App.RunInTransaction(func(tx core.App) error {
		if _, err := policy.AuthorizeSection(tx, tenant.Principal, e.Request.PathValue("slug"), section); err != nil {
			return err
		}
		row, finish, err := recurringDocumentRecord(e, tx, tenant)
		if err != nil {
			return err
		}
		if active && row.GetString("next_run_date") == "" {
			return recurringJournalValidation("This schedule has ended. Create a new schedule to run it again.")
		}
		row.Set("is_active", active)
		if active {
			row.Set("paused_reason", "")
		}
		if err := tx.Save(row); err != nil {
			return err
		}
		if finish != nil {
			if err := finish(tx); err != nil {
				return err
			}
		}
		item, err = recurringDocumentProjection(tx, row)
		return err
	})
	if err != nil {
		return recurringDocumentError(e, err)
	}
	return e.JSON(http.StatusOK, item)
}

func applyRecurringDocumentInput(tx core.App, row *core.Record, input *recurringDocumentInput) error {
	company := row.GetString("company")
	kind := row.GetString("document_kind")
	role := "is_customer"
	if kind == "bill" {
		role = "is_vendor"
		if input.BillType == "reimbursement" || input.BillType == "employee_reimbursement" {
			role = "is_employee"
			input.BillType = "employee_reimbursement"
		} else if input.BillType != "" && input.BillType != "vendor" {
			return recurringJournalValidation("Select a valid bill type.")
		}
		input.Mode = "draft"
	}
	if input.Mode == "" {
		input.Mode = "draft"
	}
	switch input.Mode {
	case "draft", "post", "post_and_email":
	default:
		return recurringJournalValidation("Select a valid automation mode.")
	}
	contact, err := recurringDocumentReference(tx, "contacts", company, input.ContactID, "Select a contact from this company.")
	if err != nil {
		return err
	}
	if !contact.GetBool(role) || !contact.GetBool("is_active") || contact.GetString("deleted_at") != "" {
		return recurringJournalValidation("Select an active contact with the document's role.")
	}
	if strings.TrimSpace(input.Name) == "" {
		input.Name = contact.GetString("display_name")
	}
	if len([]rune(input.VendorReference)) > 100 || len(input.Memo) > 65535 || strings.ContainsRune(input.Memo+input.VendorReference, 0) {
		return recurringJournalValidation("Enter a valid memo and reference.")
	}
	if len(input.Lines) == 0 || len(input.Lines) > 1000 {
		return recurringJournalValidation("Enter between one and 1000 document lines.")
	}
	for _, line := range input.Lines {
		quantity, err := strconv.ParseFloat(line.Quantity, 64)
		if err != nil || !(quantity > 0 && quantity <= 1000000) || line.UnitPriceCents < 0 {
			return recurringJournalValidation("Enter a positive quantity and a nonnegative price on every line.")
		}
		if _, err := (ledger.Cents(1)).MultiplyDecimal(line.Quantity, ledger.RoundHalfAwayFromZero); err != nil {
			return recurringJournalValidation("Enter a decimal quantity on every line.")
		}
		for _, reference := range []struct {
			table, message string
			id             int64
		}{
			{"accounts", "Select an account from this company.", line.AccountID},
			{"items", "Select an item from this company.", line.ItemID},
			{"tax_codes", "Select a tax code from this company.", line.TaxCodeID},
			{"tax_codes", "Select a second tax code from this company.", line.SecondaryTaxCodeID},
		} {
			if reference.id != 0 || reference.table == "accounts" {
				if _, err := recurringDocumentReference(tx, reference.table, company, reference.id, reference.message); err != nil {
					return err
				}
			}
		}
	}
	terms := ""
	if input.TermsID != 0 {
		term, err := recurringDocumentReference(tx, "payment_terms", company, input.TermsID, "Select terms from this company.")
		if err != nil {
			return err
		}
		terms = term.Id
	}
	row.Set("terms", terms)
	row.Set("automation_mode", input.Mode)
	row.Set("template", input.recurringDocumentContent)
	return applyRecurringSchedule(row, &input.recurringScheduleInput)
}

func recurringDocumentReference(tx core.App, table, company string, id int64, message string) (*core.Record, error) {
	if id <= 0 {
		return nil, recurringJournalValidation(message)
	}
	row, err := tx.FindFirstRecordByFilter(table, "company = {:company} && public_id = {:id}",
		dbx.Params{"company": company, "id": id})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, recurringJournalValidation(message)
	}
	return row, err
}
