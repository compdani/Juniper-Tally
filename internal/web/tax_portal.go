package web

import (
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
)

const (
	taxAgenciesPath = APIPrefix + "/companies/{slug}/tax-agencies"
	taxCodesPath    = APIPrefix + "/companies/{slug}/tax-codes"
	taxReturnsPath  = APIPrefix + "/companies/{slug}/tax-returns"
	ccaPoolsPath    = APIPrefix + "/companies/{slug}/cca-pools"
	ccaReportPath   = APIPrefix + "/companies/{slug}/reports/cca"

	portalCustomerInvoicesPath = APIPrefix + "/portal/customer/{slug}/invoices"
	portalEmployeePayStubsPath = APIPrefix + "/portal/employee/{slug}/pay-stubs"
)

// RegisterTaxAndPortalRoutes mounts staff tax and CCA routes plus the
// customer and employee portal self-service projections.
func RegisterTaxAndPortalRoutes(r *router.Router[*core.RequestEvent], policy *access.Access, service *ledger.Service) {
	r.GET(taxAgenciesPath, func(e *core.RequestEvent) error {
		return listTaxAgencies(e, policy)
	})
	r.POST(taxAgenciesPath, func(e *core.RequestEvent) error {
		return createTaxAgency(e, policy, service)
	})
	r.GET(taxCodesPath, func(e *core.RequestEvent) error {
		return listTaxCodes(e, policy)
	})
	r.POST(taxCodesPath, func(e *core.RequestEvent) error {
		return createTaxCode(e, policy, service)
	})
	r.GET(taxReturnsPath, func(e *core.RequestEvent) error {
		return listTaxReturns(e, policy)
	})
	r.POST(taxReturnsPath, func(e *core.RequestEvent) error {
		return prepareTaxReturn(e, policy, service)
	})
	r.POST(taxReturnsPath+"/{id}/actions/file", func(e *core.RequestEvent) error {
		return fileTaxReturn(e, policy, service)
	})
	r.POST(taxReturnsPath+"/{id}/actions/void", func(e *core.RequestEvent) error {
		return voidTaxReturn(e, policy, service)
	})
	r.POST(ccaPoolsPath, func(e *core.RequestEvent) error {
		return upsertCCAPool(e, policy, service)
	})
	r.GET(ccaReportPath, func(e *core.RequestEvent) error {
		return ccaSchedule(e, policy, service)
	})
	r.GET(portalCustomerInvoicesPath, func(e *core.RequestEvent) error {
		return portalCustomerInvoices(e, policy)
	})
	r.GET(portalEmployeePayStubsPath, func(e *core.RequestEvent) error {
		return portalEmployeePayStubs(e, policy)
	})
}

func createTaxAgency(e *core.RequestEvent, policy *access.Access, service *ledger.Service) error {
	tenant, err := authorizeTaxSection(e, policy, auth.SectionAccounting)
	if err != nil {
		return err
	}
	if service == nil {
		return e.InternalServerError("Tax routes are not configured.", nil)
	}
	var input ledger.TaxAgencyInput
	if err := decodeStrictJSON(e, &input); err != nil {
		return err
	}
	result, err := service.SaveTaxAgency(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
	if err != nil {
		return taxAPIError(e, err)
	}
	return e.JSON(http.StatusCreated, result)
}

func createTaxCode(e *core.RequestEvent, policy *access.Access, service *ledger.Service) error {
	tenant, err := authorizeTaxSection(e, policy, auth.SectionAccounting)
	if err != nil {
		return err
	}
	if service == nil {
		return e.InternalServerError("Tax routes are not configured.", nil)
	}
	var input ledger.TaxCodeInput
	if err := decodeStrictJSON(e, &input); err != nil {
		return err
	}
	result, err := service.SaveTaxCode(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
	if err != nil {
		return taxAPIError(e, err)
	}
	return e.JSON(http.StatusCreated, result)
}

func prepareTaxReturn(e *core.RequestEvent, policy *access.Access, service *ledger.Service) error {
	tenant, err := authorizeTaxSection(e, policy, auth.SectionAccounting)
	if err != nil {
		return err
	}
	if service == nil {
		return e.InternalServerError("Tax routes are not configured.", nil)
	}
	var input ledger.TaxReturnInput
	if err := decodeStrictJSON(e, &input); err != nil {
		return err
	}
	result, err := service.PrepareTaxReturn(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
	if err != nil {
		return taxAPIError(e, err)
	}
	return e.JSON(http.StatusCreated, result)
}

func fileTaxReturn(e *core.RequestEvent, policy *access.Access, service *ledger.Service) error {
	tenant, err := authorizeTaxSection(e, policy, auth.SectionAccounting)
	if err != nil {
		return err
	}
	if service == nil {
		return e.InternalServerError("Tax routes are not configured.", nil)
	}
	id, err := positivePublicID(e.Request.PathValue("id"))
	if err != nil {
		return e.NotFoundError("The requested tax return wasn't found.", nil)
	}
	var body struct {
		SettlementAccountID int64 `json:"settlement_account_id"`
	}
	if err := decodeStrictJSON(e, &body); err != nil {
		return err
	}
	result, err := service.FileTaxReturn(e.Request.Context(), tenant.Principal, tenant.Company.Id, id, body.SettlementAccountID)
	if err != nil {
		return taxAPIError(e, err)
	}
	return e.JSON(http.StatusOK, result)
}

func voidTaxReturn(e *core.RequestEvent, policy *access.Access, service *ledger.Service) error {
	tenant, err := authorizeTaxSection(e, policy, auth.SectionAccounting)
	if err != nil {
		return err
	}
	if service == nil {
		return e.InternalServerError("Tax routes are not configured.", nil)
	}
	id, err := positivePublicID(e.Request.PathValue("id"))
	if err != nil {
		return e.NotFoundError("The requested tax return wasn't found.", nil)
	}
	if e.Request.ContentLength > 0 {
		var body struct{}
		if err := decodeStrictJSON(e, &body); err != nil {
			return err
		}
	}
	result, err := service.VoidTaxReturn(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
	if err != nil {
		return taxAPIError(e, err)
	}
	return e.JSON(http.StatusOK, result)
}

func upsertCCAPool(e *core.RequestEvent, policy *access.Access, service *ledger.Service) error {
	tenant, err := authorizeTaxSection(e, policy, auth.SectionAccounting)
	if err != nil {
		return err
	}
	if service == nil {
		return e.InternalServerError("Tax routes are not configured.", nil)
	}
	var body struct {
		TaxYear         int    `json:"tax_year"`
		CCAClass        string `json:"cca_class"`
		OpeningUCCCents int64  `json:"opening_ucc_cents"`
	}
	if err := decodeStrictJSON(e, &body); err != nil {
		return err
	}
	opening, err := ledger.NewCents(body.OpeningUCCCents)
	if err != nil {
		return e.BadRequestError("The opening UCC is out of range.", nil)
	}
	result, err := service.UpsertCCAPool(e.Request.Context(), tenant.Principal, tenant.Company.Id, body.TaxYear, body.CCAClass, opening)
	if err != nil {
		return taxAPIError(e, err)
	}
	return e.JSON(http.StatusOK, result)
}

func ccaSchedule(e *core.RequestEvent, policy *access.Access, service *ledger.Service) error {
	tenant, err := authorizeTaxRead(e, policy)
	if err != nil {
		return err
	}
	if service == nil {
		return e.InternalServerError("Tax routes are not configured.", nil)
	}
	raw := strings.TrimSpace(e.Request.URL.Query().Get("tax_year"))
	year, err := strconv.Atoi(raw)
	if err != nil || raw == "" || strconv.Itoa(year) != raw {
		return e.BadRequestError("tax_year must be a four-digit year.", nil)
	}
	report, err := service.CCASchedule(e.Request.Context(), tenant.Principal, tenant.Company.Id, year)
	if err != nil {
		return taxAPIError(e, err)
	}
	return e.JSON(http.StatusOK, report)
}

func listTaxAgencies(e *core.RequestEvent, policy *access.Access) error {
	tenant, err := authorizeTaxSection(e, policy, auth.SectionAccounting)
	if err != nil {
		return err
	}
	records, err := e.App.FindRecordsByFilter(
		ledger.CollectionTaxAgencies,
		"company = {:company}",
		"public_id",
		200,
		0,
		dbx.Params{"company": tenant.Company.Id},
	)
	if err != nil {
		return e.InternalServerError("Couldn't load tax agencies.", err)
	}
	items := make([]ledger.TaxAgencyResult, 0, len(records))
	for _, rec := range records {
		items = append(items, ledger.TaxAgencyResult{
			ID:                 int64(rec.GetFloat("public_id")),
			Name:               rec.GetString("name"),
			RegistrationNumber: rec.GetString("registration_number"),
			LiabilityAccountID: relationPublicID(e.App, ledger.CollectionAccounts, rec.GetString("liability_account")),
			IsActive:           rec.GetBool("is_active"),
			Created:            rec.GetDateTime("created").String(),
			Updated:            rec.GetDateTime("updated").String(),
		})
	}
	return e.JSON(http.StatusOK, struct {
		Items []ledger.TaxAgencyResult `json:"items"`
	}{items})
}

func listTaxCodes(e *core.RequestEvent, policy *access.Access) error {
	tenant, err := authorizeTaxSection(e, policy, auth.SectionAccounting)
	if err != nil {
		return err
	}
	records, err := e.App.FindRecordsByFilter(
		ledger.CollectionTaxCodes,
		"company = {:company}",
		"public_id",
		200,
		0,
		dbx.Params{"company": tenant.Company.Id},
	)
	if err != nil {
		return e.InternalServerError("Couldn't load tax codes.", err)
	}
	items := make([]ledger.TaxCodeResult, 0, len(records))
	for _, rec := range records {
		items = append(items, ledger.TaxCodeResult{
			ID:            int64(rec.GetFloat("public_id")),
			TaxAgencyID:   relationPublicID(e.App, ledger.CollectionTaxAgencies, rec.GetString("tax_agency")),
			Code:          rec.GetString("code"),
			Name:          rec.GetString("name"),
			Rate:          rec.GetString("rate"),
			IsRecoverable: rec.GetBool("is_recoverable"),
			IsActive:      rec.GetBool("is_active"),
			Created:       rec.GetDateTime("created").String(),
			Updated:       rec.GetDateTime("updated").String(),
		})
	}
	return e.JSON(http.StatusOK, struct {
		Items []ledger.TaxCodeResult `json:"items"`
	}{items})
}

func listTaxReturns(e *core.RequestEvent, policy *access.Access) error {
	tenant, err := authorizeTaxSection(e, policy, auth.SectionAccounting)
	if err != nil {
		return err
	}
	records, err := e.App.FindRecordsByFilter(
		ledger.CollectionTaxReturns,
		"company = {:company} && deleted_at = ''",
		"public_id",
		200,
		0,
		dbx.Params{"company": tenant.Company.Id},
	)
	if err != nil {
		return e.InternalServerError("Couldn't load tax returns.", err)
	}
	items := make([]ledger.TaxReturnResult, 0, len(records))
	for _, rec := range records {
		filedAt := ""
		if !rec.GetDateTime("filed_at").IsZero() {
			filedAt = rec.GetDateTime("filed_at").String()
		}
		items = append(items, ledger.TaxReturnResult{
			ID:               int64(rec.GetFloat("public_id")),
			TaxAgencyID:      relationPublicID(e.App, ledger.CollectionTaxAgencies, rec.GetString("tax_agency")),
			PeriodStart:      rec.GetString("period_start"),
			PeriodEnd:        rec.GetString("period_end"),
			Status:           rec.GetString("status"),
			SalesTaxCents:    int64(rec.GetFloat("sales_tax_cents")),
			InputTaxCents:    int64(rec.GetFloat("input_tax_cents")),
			AdjustmentsCents: int64(rec.GetFloat("adjustments_cents")),
			NetTaxCents:      int64(rec.GetFloat("net_tax_cents")),
			Notes:            rec.GetString("notes"),
			JournalEntryID:   relationPublicID(e.App, ledger.CollectionJournalEntries, rec.GetString("journal_entry")),
			FiledAt:          filedAt,
			Created:          rec.GetDateTime("created").String(),
			Updated:          rec.GetDateTime("updated").String(),
		})
	}
	return e.JSON(http.StatusOK, struct {
		Items []ledger.TaxReturnResult `json:"items"`
	}{items})
}

type portalInvoice struct {
	ID              int64  `json:"id"`
	InvoiceNo       string `json:"invoice_no"`
	InvoiceDate     string `json:"invoice_date"`
	DueDate         string `json:"due_date"`
	Status          string `json:"status"`
	SubtotalCents   int64  `json:"subtotal_cents"`
	TaxCents        int64  `json:"tax_cents"`
	TotalCents      int64  `json:"total_cents"`
	AmountPaidCents int64  `json:"amount_paid_cents"`
	Memo            string `json:"memo"`
}

type portalPayStub struct {
	ID                 int64  `json:"id"`
	PayRunID           int64  `json:"pay_run_id"`
	PayRunNo           string `json:"pay_run_no"`
	PeriodStart        string `json:"period_start"`
	PeriodEnd          string `json:"period_end"`
	PayDate            string `json:"pay_date"`
	Province           string `json:"province"`
	Hours              string `json:"hours"`
	RegularPayCents    int64  `json:"regular_pay_cents"`
	VacationPayCents   int64  `json:"vacation_pay_cents"`
	GrossCents         int64  `json:"gross_cents"`
	CPPCents           int64  `json:"cpp_cents"`
	EICents            int64  `json:"ei_cents"`
	FederalTaxCents    int64  `json:"federal_tax_cents"`
	ProvincialTaxCents int64  `json:"provincial_tax_cents"`
	NetPayCents        int64  `json:"net_pay_cents"`
}

func portalCustomerInvoices(e *core.RequestEvent, policy *access.Access) error {
	tenant, err := authorizePortal(e, policy, access.ActorCustomer)
	if err != nil {
		return err
	}
	contact, err := portalLinkedContact(e.App, tenant)
	if err != nil {
		return access.ToAPIError(e, err)
	}
	records, err := e.App.FindRecordsByFilter(
		ledger.CollectionInvoices,
		"company = {:company} && contact = {:contact} && deleted_at = ''",
		"invoice_date,public_id",
		200,
		0,
		dbx.Params{"company": tenant.Company.Id, "contact": contact.Id},
	)
	if err != nil {
		return e.InternalServerError("Couldn't load invoices.", err)
	}
	items := make([]portalInvoice, 0)
	for _, rec := range records {
		switch rec.GetString("status") {
		case "posted", "partial", "paid":
		default:
			continue
		}
		items = append(items, portalInvoice{
			ID:              int64(rec.GetFloat("public_id")),
			InvoiceNo:       rec.GetString("invoice_no"),
			InvoiceDate:     rec.GetString("invoice_date"),
			DueDate:         rec.GetString("due_date"),
			Status:          rec.GetString("status"),
			SubtotalCents:   int64(rec.GetFloat("subtotal_cents")),
			TaxCents:        int64(rec.GetFloat("tax_cents")),
			TotalCents:      int64(rec.GetFloat("total_cents")),
			AmountPaidCents: int64(rec.GetFloat("amount_paid_cents")),
			Memo:            rec.GetString("memo"),
		})
	}
	return e.JSON(http.StatusOK, struct {
		Items []portalInvoice `json:"items"`
	}{items})
}

func portalEmployeePayStubs(e *core.RequestEvent, policy *access.Access) error {
	tenant, err := authorizePortal(e, policy, access.ActorEmployee)
	if err != nil {
		return err
	}
	contact, err := portalLinkedContact(e.App, tenant)
	if err != nil {
		return access.ToAPIError(e, err)
	}
	records, err := e.App.FindRecordsByFilter(
		ledger.CollectionPayRunItems,
		"company = {:company} && contact = {:contact}",
		"public_id",
		200,
		0,
		dbx.Params{"company": tenant.Company.Id, "contact": contact.Id},
	)
	if err != nil {
		return e.InternalServerError("Couldn't load pay stubs.", err)
	}
	items := make([]portalPayStub, 0)
	for _, rec := range records {
		run, err := e.App.FindRecordById(ledger.CollectionPayRuns, rec.GetString("pay_run"))
		if err != nil || run == nil || run.GetString("company") != tenant.Company.Id || run.GetString("status") != "posted" {
			continue
		}
		items = append(items, portalPayStub{
			ID:                 int64(rec.GetFloat("public_id")),
			PayRunID:           int64(run.GetFloat("public_id")),
			PayRunNo:           run.GetString("pay_run_no"),
			PeriodStart:        run.GetString("period_start"),
			PeriodEnd:          run.GetString("period_end"),
			PayDate:            run.GetString("pay_date"),
			Province:           rec.GetString("province"),
			Hours:              rec.GetString("hours"),
			RegularPayCents:    int64(rec.GetFloat("regular_pay_cents")),
			VacationPayCents:   int64(rec.GetFloat("vacation_pay_cents")),
			GrossCents:         int64(rec.GetFloat("gross_cents")),
			CPPCents:           int64(rec.GetFloat("cpp_cents")),
			EICents:            int64(rec.GetFloat("ei_cents")),
			FederalTaxCents:    int64(rec.GetFloat("federal_tax_cents")),
			ProvincialTaxCents: int64(rec.GetFloat("provincial_tax_cents")),
			NetPayCents:        int64(rec.GetFloat("net_pay_cents")),
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].PayDate == items[j].PayDate {
			return items[i].ID < items[j].ID
		}
		return items[i].PayDate < items[j].PayDate
	})
	return e.JSON(http.StatusOK, struct {
		Items []portalPayStub `json:"items"`
	}{items})
}

func authorizeTaxSection(e *core.RequestEvent, policy *access.Access, section auth.Section) (*access.AuthorizedTenant, error) {
	e.Response.Header().Set("Cache-Control", "no-store")
	if policy == nil {
		return nil, e.InternalServerError("Tax routes are not configured.", nil)
	}
	return authorizeSectionRoute(e, policy, section)
}

func authorizeTaxRead(e *core.RequestEvent, policy *access.Access) (*access.AuthorizedTenant, error) {
	e.Response.Header().Set("Cache-Control", "no-store")
	if policy == nil {
		return nil, e.InternalServerError("Tax routes are not configured.", nil)
	}
	actor, err := policy.AuthenticateRequest(e.App, e)
	if err != nil {
		return nil, access.ToAPIError(e, err)
	}
	tenant, err := policy.AuthorizeCompanyBySlug(e.App, actor, e.Request.PathValue("slug"), access.CompanyAuthOptions{
		AllowedAudiences: []access.ActorKind{access.ActorStaff},
		AnySection:       []auth.Section{auth.SectionAccounting, auth.SectionReports},
	})
	if err != nil {
		return nil, access.ToAPIError(e, err)
	}
	return tenant, nil
}

func authorizePortal(e *core.RequestEvent, policy *access.Access, kind access.ActorKind) (*access.AuthorizedTenant, error) {
	e.Response.Header().Set("Cache-Control", "no-store")
	if policy == nil {
		return nil, e.InternalServerError("Portal routes are not configured.", nil)
	}
	actor, err := policy.AuthenticateRequest(e.App, e)
	if err != nil {
		return nil, access.ToAPIError(e, err)
	}
	tenant, err := policy.AuthorizeCompanyBySlug(e.App, actor, e.Request.PathValue("slug"), access.CompanyAuthOptions{
		AllowedAudiences: []access.ActorKind{kind},
	})
	if err != nil {
		return nil, access.ToAPIError(e, err)
	}
	return tenant, nil
}

func portalLinkedContact(app core.App, tenant *access.AuthorizedTenant) (*core.Record, error) {
	if app == nil || tenant == nil || tenant.Company == nil || tenant.PortalLink == nil {
		return nil, access.ErrAccessDenied
	}
	ref := strings.TrimSpace(tenant.PortalLink.GetString("contact_record_id"))
	if ref == "" {
		ref = strings.TrimSpace(tenant.PortalLink.GetString("contact_ref"))
	}
	if ref == "" {
		if id := int64(tenant.PortalLink.GetFloat("contact_id")); id > 0 {
			ref = strconv.FormatInt(id, 10)
		}
	}
	if ref == "" {
		return nil, access.ErrAccessDenied
	}
	if rec, err := app.FindRecordById(ledger.CollectionContacts, ref); err == nil && rec != nil {
		if rec.GetString("company") == tenant.Company.Id && rec.GetDateTime("deleted_at").IsZero() {
			return rec, nil
		}
		return nil, access.ErrAccessDenied
	}
	publicID, err := strconv.ParseInt(ref, 10, 64)
	if err != nil || publicID < 1 {
		return nil, access.ErrAccessDenied
	}
	rec, err := app.FindFirstRecordByFilter(
		ledger.CollectionContacts,
		"company = {:company} && public_id = {:id} && deleted_at = ''",
		dbx.Params{"company": tenant.Company.Id, "id": publicID},
	)
	if err != nil || rec == nil {
		return nil, access.ErrAccessDenied
	}
	return rec, nil
}

func relationPublicID(app core.App, collection, recordID string) int64 {
	if app == nil || recordID == "" {
		return 0
	}
	rec, err := app.FindRecordById(collection, recordID)
	if err != nil || rec == nil {
		return 0
	}
	return int64(rec.GetFloat("public_id"))
}

func taxAPIError(e *core.RequestEvent, err error) error {
	switch {
	case errors.Is(err, ledger.ErrInvalidDocument),
		errors.Is(err, ledger.ErrInvalidDate),
		errors.Is(err, ledger.ErrInvalidDecimal),
		errors.Is(err, ledger.ErrAmountRange),
		errors.Is(err, ledger.ErrUnbalanced):
		return e.BadRequestError("The tax request contains invalid fields.", nil)
	case errors.Is(err, ledger.ErrDocumentNotFound), errors.Is(err, ledger.ErrJournalNotFound):
		return e.NotFoundError("The requested tax record wasn't found.", nil)
	case errors.Is(err, ledger.ErrDocumentConflict), errors.Is(err, ledger.ErrTaxPeriodFiled):
		return e.Error(http.StatusConflict, "The tax record conflicts with an existing record.", nil)
	case errors.Is(err, ledger.ErrPeriodLocked):
		return e.Error(http.StatusLocked, "The selected posting period is locked.", nil)
	default:
		return access.ToAPIError(e, err)
	}
}
