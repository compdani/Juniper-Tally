package web

import (
	"errors"
	"net/http"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
)

// RegisterSubledgerDocumentRoutes mounts Work Items 33, 34, and 39 AR/AP
// document lifecycle endpoints (invoices, credit memos, customer receipts,
// bills, bill payments) and the AR/AP aging report endpoint.
func RegisterSubledgerDocumentRoutes(r *router.Router[*core.RequestEvent], policy *access.Access, service *ledger.Service) {
	base := APIPrefix + "/companies/{slug}"

	registerSalesReceiptRoutes(r, base, policy, service)
	registerDocumentPrintRoutes(r, policy, base)
	for report, kind := range map[string]ledger.AgingKind{"open-invoices": ledger.AgingReceivable, "open-bills": ledger.AgingPayable} {
		r.POST(base+"/reports/"+report+"/reconcile", func(e *core.RequestEvent) error {
			tenant, err := authorizeSectionRoute(e, policy, auth.SectionReports)
			if err != nil {
				return err
			}
			result, err := service.ReconcileDocuments(e.Request.Context(), tenant.Principal, tenant.Company.Id, kind, 0)
			if err != nil {
				return documentAPIError(e, err)
			}
			return e.JSON(http.StatusOK, result)
		})
	}

	// Invoices
	r.GET(base+"/invoices", func(e *core.RequestEvent) error {
		return listSubledgerDocs(e, policy, auth.SectionCustomers, ledger.CollectionInvoices, "invoice_no,invoice_date,due_date,status,subtotal_cents,tax_cents,total_cents,amount_paid_cents,reconciled_cents,memo,updated")
	})
	r.POST(base+"/invoices", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionCustomers)
		if err != nil {
			return err
		}
		var input ledger.InvoiceInput
		if err := decodeStrictJSON(e, &input); err != nil || input.ID != 0 {
			if err != nil {
				return err
			}
			return e.BadRequestError("Submit one valid invoice without a body ID.", nil)
		}
		res, err := service.SaveInvoice(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusCreated, res)
	})
	r.PUT(base+"/invoices/{id}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionCustomers)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested invoice wasn't found.", nil)
		}
		var input ledger.InvoiceInput
		if err := decodeStrictJSON(e, &input); err != nil || input.ID != 0 {
			if err != nil {
				return err
			}
			return e.BadRequestError("Submit one valid invoice without a body ID.", nil)
		}
		input.ID = id
		// GuardsEditLockedForm: a staff save honours the editor's lease and
		// refuses while someone else holds it.
		return runStaffLedgerAction(e, policy, tenant, ledger.CollectionInvoices, id, func(s *ledger.Service) (ledger.InvoiceResult, error) {
			return s.SaveInvoice(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
		})
	})
	r.POST(base+"/invoices/{id}/actions/{action}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionCustomers)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested invoice wasn't found.", nil)
		}
		switch e.Request.PathValue("action") {
		case "reconcile":
			result, err := service.ReconcileDocuments(e.Request.Context(), tenant.Principal, tenant.Company.Id, ledger.AgingReceivable, id)
			if err != nil {
				return documentAPIError(e, err)
			}
			return e.JSON(http.StatusOK, result)
		case "post":
			return runStaffLedgerAction(e, policy, tenant, ledger.CollectionInvoices, id, func(s *ledger.Service) (ledger.InvoiceResult, error) {
				return s.PostInvoice(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
			})
		case "void":
			return runStaffLedgerAction(e, policy, tenant, ledger.CollectionInvoices, id, func(s *ledger.Service) (ledger.InvoiceResult, error) {
				return s.VoidInvoice(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
			})
		default:
			return e.NotFoundError("The requested invoice action wasn't found.", nil)
		}
	})

	// Credit Memos
	r.GET(base+"/credit-memos", func(e *core.RequestEvent) error {
		return listSubledgerDocs(e, policy, auth.SectionCustomers, ledger.CollectionCreditMemos, "credit_memo_no,credit_memo_date,status,subtotal_cents,tax_cents,total_cents,memo,updated")
	})
	r.POST(base+"/credit-memos", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionCustomers)
		if err != nil {
			return err
		}
		var input ledger.CreditMemoInput
		if err := decodeStrictJSON(e, &input); err != nil {
			return err
		}
		if input.ID != 0 {
			// An update honours the editor's lease (GuardsEditLockedForm).
			return runStaffLedgerAction(e, policy, tenant, ledger.CollectionCreditMemos, input.ID, func(s *ledger.Service) (ledger.CreditMemoResult, error) {
				return s.SaveCreditMemo(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
			})
		}
		res, err := service.SaveCreditMemo(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusCreated, res)
	})
	r.POST(base+"/credit-memos/{id}/actions/{action}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionCustomers)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested credit memo wasn't found.", nil)
		}
		switch e.Request.PathValue("action") {
		case "post":
			return runStaffLedgerAction(e, policy, tenant, ledger.CollectionCreditMemos, id, func(s *ledger.Service) (ledger.CreditMemoResult, error) {
				return s.PostCreditMemo(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
			})
		case "void":
			return runStaffLedgerAction(e, policy, tenant, ledger.CollectionCreditMemos, id, func(s *ledger.Service) (ledger.CreditMemoResult, error) {
				return s.VoidCreditMemo(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
			})
		default:
			return e.NotFoundError("The requested credit memo action wasn't found.", nil)
		}
	})

	// Customer Receipts
	r.POST(base+"/customer-receipts", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionCustomers)
		if err != nil {
			return err
		}
		var input ledger.CustomerReceiptInput
		if err := decodeStrictJSON(e, &input); err != nil {
			return err
		}
		if input.ID != 0 {
			// An update honours the editor's lease (GuardsEditLockedForm).
			return runStaffLedgerAction(e, policy, tenant, ledger.CollectionCustomerReceipts, input.ID, func(s *ledger.Service) (ledger.CustomerReceiptResult, error) {
				return s.SaveCustomerReceipt(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
			})
		}
		res, err := service.SaveCustomerReceipt(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusCreated, res)
	})
	r.POST(base+"/customer-receipts/{id}/actions/{action}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionCustomers)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested receipt wasn't found.", nil)
		}
		switch e.Request.PathValue("action") {
		case "post":
			return runStaffLedgerAction(e, policy, tenant, ledger.CollectionCustomerReceipts, id, func(s *ledger.Service) (ledger.CustomerReceiptResult, error) {
				return s.PostCustomerReceipt(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
			})
		case "void":
			return runStaffLedgerAction(e, policy, tenant, ledger.CollectionCustomerReceipts, id, func(s *ledger.Service) (ledger.CustomerReceiptResult, error) {
				return s.VoidCustomerReceipt(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
			})
		default:
			return e.NotFoundError("The requested receipt action wasn't found.", nil)
		}
	})

	r.POST(base+"/currencies", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionSettings)
		if err != nil {
			return err
		}
		var input struct {
			CurrencyCode string `json:"currency_code"`
		}
		if err := decodeStrictJSON(e, &input); err != nil {
			return err
		}
		result, err := service.EnableCompanyCurrency(e.Request.Context(), tenant.Principal, tenant.Company.Id, input.CurrencyCode)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusOK, result)
	})

	// Bills
	r.GET(base+"/bills", func(e *core.RequestEvent) error {
		return listSubledgerDocs(e, policy, auth.SectionVendors, ledger.CollectionBills, "bill_type,bill_no,vendor_reference,bill_date,due_date,status,subtotal_cents,tax_cents,total_cents,amount_paid_cents,reconciled_cents,currency_code,fx_rate,has_home_total_cents,home_total_cents,memo,updated")
	})
	r.POST(base+"/bills", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionVendors)
		if err != nil {
			return err
		}
		var input ledger.BillInput
		if err := decodeStrictJSON(e, &input); err != nil || input.ID != 0 {
			if err != nil {
				return err
			}
			return e.BadRequestError("Submit one valid bill without a body ID.", nil)
		}
		if key := e.Request.Header.Get("Idempotency-Key"); key != "" {
			input.IdempotencyKey = key
		}
		res, err := service.SaveBill(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusCreated, res)
	})
	r.PUT(base+"/bills/{id}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionVendors)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested bill wasn't found.", nil)
		}
		var input ledger.BillInput
		if err := decodeStrictJSON(e, &input); err != nil || input.ID != 0 {
			if err != nil {
				return err
			}
			return e.BadRequestError("Submit one valid bill without a body ID.", nil)
		}
		input.ID = id
		if key := e.Request.Header.Get("Idempotency-Key"); key != "" {
			input.IdempotencyKey = key
		}
		return runStaffLedgerAction(e, policy, tenant, ledger.CollectionBills, id, func(s *ledger.Service) (ledger.BillResult, error) {
			return s.SaveBill(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
		})
	})
	r.POST(base+"/bills/{id}/actions/{action}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionVendors)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested bill wasn't found.", nil)
		}
		switch e.Request.PathValue("action") {
		case "reconcile":
			result, err := service.ReconcileDocuments(e.Request.Context(), tenant.Principal, tenant.Company.Id, ledger.AgingPayable, id)
			if err != nil {
				return documentAPIError(e, err)
			}
			return e.JSON(http.StatusOK, result)
		case "post":
			return runStaffLedgerAction(e, policy, tenant, ledger.CollectionBills, id, func(s *ledger.Service) (ledger.BillResult, error) {
				return s.PostBill(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
			})
		case "void":
			return runStaffLedgerAction(e, policy, tenant, ledger.CollectionBills, id, func(s *ledger.Service) (ledger.BillResult, error) {
				return s.VoidBill(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
			})
		default:
			return e.NotFoundError("The requested bill action wasn't found.", nil)
		}
	})

	// Bill Payments
	r.POST(base+"/bill-payments", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionVendors)
		if err != nil {
			return err
		}
		var input ledger.BillPaymentInput
		if err := decodeStrictJSON(e, &input); err != nil {
			return err
		}
		if key := e.Request.Header.Get("Idempotency-Key"); key != "" {
			input.IdempotencyKey = key
		}
		if input.ID != 0 {
			// An update honours the editor's lease (GuardsEditLockedForm).
			return runStaffLedgerAction(e, policy, tenant, ledger.CollectionBillPayments, input.ID, func(s *ledger.Service) (ledger.BillPaymentResult, error) {
				return s.SaveBillPayment(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
			})
		}
		res, err := service.SaveBillPayment(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusCreated, res)
	})
	r.POST(base+"/bill-payments/{id}/actions/{action}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionVendors)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested bill payment wasn't found.", nil)
		}
		switch e.Request.PathValue("action") {
		case "post":
			return runStaffLedgerAction(e, policy, tenant, ledger.CollectionBillPayments, id, func(s *ledger.Service) (ledger.BillPaymentResult, error) {
				return s.PostBillPayment(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
			})
		case "void":
			return runStaffLedgerAction(e, policy, tenant, ledger.CollectionBillPayments, id, func(s *ledger.Service) (ledger.BillPaymentResult, error) {
				return s.VoidBillPayment(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
			})
		default:
			return e.NotFoundError("The requested bill payment action wasn't found.", nil)
		}
	})

	// AR / AP Aging Report
	r.GET(base+"/reports/aging", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionReports)
		if err != nil {
			return err
		}
		kind := ledger.AgingKind(strings.ToLower(strings.TrimSpace(e.Request.URL.Query().Get("kind"))))
		if kind == "" {
			kind = ledger.AgingReceivable
		}
		asOf := strings.TrimSpace(e.Request.URL.Query().Get("as_of"))
		report, err := service.AgingReport(e.Request.Context(), tenant.Principal, tenant.Company.Id, asOf, kind)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusOK, report)
	})
}

func authorizeSectionRoute(e *core.RequestEvent, policy *access.Access, section auth.Section) (*access.AuthorizedTenant, error) {
	e.Response.Header().Set("Cache-Control", "no-store")
	actor, err := policy.AuthenticateRequest(e.App, e)
	if err != nil {
		return nil, access.ToAPIError(e, err)
	}
	tenant, err := policy.AuthorizeSection(e.App, actor, e.Request.PathValue("slug"), section)
	if err != nil {
		return nil, access.ToAPIError(e, err)
	}
	return tenant, nil
}

func listSubledgerDocs(e *core.RequestEvent, policy *access.Access, section auth.Section, collection, fieldsCSV string) error {
	tenant, err := authorizeSectionRoute(e, policy, section)
	if err != nil {
		return err
	}
	records, err := e.App.FindRecordsByFilter(
		collection,
		"company = {:company} && deleted_at = ''",
		"-public_id",
		100,
		0,
		dbx.Params{"company": tenant.Company.Id},
	)
	if err != nil {
		return e.InternalServerError("Couldn't load documents.", err)
	}
	fields := strings.Split(fieldsCSV, ",")
	items := make([]map[string]any, 0, len(records))
	for _, r := range records {
		row := map[string]any{
			"id":        int64(r.GetFloat("public_id")),
			"record_id": r.Id,
		}
		if contactRecID := r.GetString("contact"); contactRecID != "" {
			if cRec, err := e.App.FindRecordById(ledger.CollectionContacts, contactRecID); err == nil &&
				cRec != nil && cRec.GetString("company") == tenant.Company.Id {
				row["contact_id"] = int64(cRec.GetFloat("public_id"))
			}
		}
		for _, f := range fields {
			row[f] = r.Get(f)
		}
		if collection == ledger.CollectionInvoices || collection == ledger.CollectionBills {
			row["balance_cents"] = r.GetInt64("total_cents") - r.GetInt64("amount_paid_cents") - r.GetInt64("reconciled_cents")
		}
		items = append(items, row)
	}
	response := map[string]any{"items": items}
	if collection == ledger.CollectionBills {
		home := strings.ToUpper(strings.TrimSpace(tenant.Company.GetString("currency_code")))
		if home == "" {
			home = "USD"
		}
		response["home_currency_code"] = home
	}
	return e.JSON(http.StatusOK, response)
}

func documentAPIError(e *core.RequestEvent, err error) error {
	switch {
	case errors.Is(err, ledger.ErrInsufficientStock):
		return e.JSON(http.StatusUnprocessableEntity, map[string]any{
			"message": "Insufficient stock to complete this transaction.",
			"errors": map[string][]string{
				"lines": {strings.TrimPrefix(err.Error(), ledger.ErrInsufficientStock.Error()+": ")},
			},
		})
	case errors.Is(err, ledger.ErrInvalidInventory), errors.Is(err, ledger.ErrInventoryConflict):
		text := err.Error()
		if i := strings.LastIndex(text, ": "); i >= 0 {
			text = strings.TrimSpace(text[i+2:])
		}
		return e.JSON(http.StatusUnprocessableEntity, map[string]any{
			"message": "The given data was invalid.",
			"errors": map[string][]string{
				"lines": {text},
			},
		})
	case errors.Is(err, ledger.ErrCreditMemoTotal):
		return e.JSON(http.StatusUnprocessableEntity, map[string]any{
			"message": "The given data was invalid.",
			"errors": map[string][]string{
				"lines": {ledger.ErrCreditMemoTotal.Error()},
			},
		})
	case errors.Is(err, ledger.ErrInvoiceTotal):
		return e.JSON(http.StatusUnprocessableEntity, map[string]any{
			"message": "The given data was invalid.",
			"errors": map[string][]string{
				"lines": {ledger.ErrInvoiceTotal.Error()},
			},
		})
	case errors.Is(err, ledger.ErrMissingExchangeRate):
		return e.Error(http.StatusUnprocessableEntity, "No exchange rate is on file for this currency and date.", nil)
	case errors.Is(err, ledger.ErrV1IdempotencyClash):
		return e.Error(http.StatusConflict, "The request key was already used for a different operation.", nil)
	case errors.Is(err, ledger.ErrInvalidDocument), errors.Is(err, ledger.ErrInvalidCommand), errors.Is(err, ledger.ErrInvalidDate), errors.Is(err, ledger.ErrAmountRange), errors.Is(err, ledger.ErrUnbalanced):
		return e.BadRequestError(err.Error(), nil)
	case errors.Is(err, ledger.ErrDocumentNotFound), errors.Is(err, ledger.ErrJournalNotFound):
		return e.NotFoundError("The requested document wasn't found.", nil)
	case errors.Is(err, ledger.ErrDocumentConflict), errors.Is(err, ledger.ErrJournalConflict):
		return e.Error(http.StatusConflict, err.Error(), nil)
	case errors.Is(err, ledger.ErrPeriodLocked):
		return e.Error(http.StatusLocked, "The selected period is locked.", nil)
	case errors.Is(err, ledger.ErrTaxPeriodFiled):
		return e.Error(http.StatusUnprocessableEntity, "This tax period has already been filed.", nil)
	default:
		return access.ToAPIError(e, err)
	}
}
