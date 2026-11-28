package web

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/reporting"
)

type documentPrintSpec struct {
	path, title, collection, number, date, lines, parent string
	section                                              auth.Section
}

var documentPrintSpecs = []documentPrintSpec{
	{"invoices", "Invoice", ledger.CollectionInvoices, "invoice_no", "invoice_date", ledger.CollectionInvoiceLines, "invoice", auth.SectionCustomers},
	{"credit-memos", "Credit Memo", ledger.CollectionCreditMemos, "credit_memo_no", "credit_memo_date", ledger.CollectionCreditMemoLines, "credit_memo", auth.SectionCustomers},
	{"estimates", "Estimate", ledger.CollectionEstimates, "estimate_no", "estimate_date", ledger.CollectionEstimateLines, "estimate", auth.SectionCustomers},
	{"sales-orders", "Sales Order", ledger.CollectionSalesOrders, "order_no", "order_date", ledger.CollectionSalesOrderLines, "sales_order", auth.SectionCustomers},
	{"sales-receipts", "Sales Receipt", ledger.CollectionSalesReceipts, "sales_receipt_no", "receipt_date", ledger.CollectionSalesReceiptLines, "sales_receipt", auth.SectionCustomers},
	{"receipts", "Customer Receipt", ledger.CollectionCustomerReceipts, "receipt_no", "receipt_date", ledger.CollectionReceiptApplications, "customer_receipt", auth.SectionCustomers},
	{"bills", "Bill", ledger.CollectionBills, "bill_no", "bill_date", ledger.CollectionBillLines, "bill", auth.SectionVendors},
	{"reimbursements", "Reimbursement", ledger.CollectionBills, "bill_no", "bill_date", ledger.CollectionBillLines, "bill", auth.SectionEmployees},
	{"bill-payments", "Bill Payment", ledger.CollectionBillPayments, "payment_no", "payment_date", ledger.CollectionBillPaymentApplications, "bill_payment", auth.SectionVendors},
	{"purchase-orders", "Purchase Order", ledger.CollectionPurchaseOrders, "po_no", "po_date", ledger.CollectionPurchaseOrderLines, "purchase_order", auth.SectionVendors},
	{"vendor-credits", "Vendor Credit", ledger.CollectionVendorCredits, "vendor_credit_no", "vendor_credit_date", ledger.CollectionVendorCreditLines, "vendor_credit", auth.SectionVendors},
	{"cheques", "Cheque", ledger.CollectionCheques, "cheque_no", "cheque_date", ledger.CollectionChequeLines, "cheque", auth.SectionBanking},
}

var documentFilenameCharacters = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

func registerDocumentPrintRoutes(r *router.Router[*core.RequestEvent], policy *access.Access, base string) {
	for _, spec := range documentPrintSpecs {
		handler := func(cheque bool) func(*core.RequestEvent) error {
			return func(e *core.RequestEvent) error {
				if spec.path == "bill-payments" {
					return withBillPaymentPrintTenant(e, policy, func(tx core.App, tenant *access.AuthorizedTenant, id int64) (reporting.DocumentPDF, string, error) {
						return loadDocumentPrint(tx, tenant.Company, spec, id, cheque)
					}, "inline")
				}
				return withDocumentPrintTenant(e, policy, spec.section, func(tx core.App, tenant *access.AuthorizedTenant, id int64) (reporting.DocumentPDF, string, error) {
					return loadDocumentPrint(tx, tenant.Company, spec, id, cheque)
				}, "inline")
			}
		}
		r.GET(base+"/"+spec.path+"/{id}/print", handler(false))
		if spec.path == "receipts" {
			r.GET(base+"/customer-receipts/{id}/print", handler(false))
		}
		if spec.path == "bill-payments" {
			r.GET(base+"/"+spec.path+"/{id}/print-cheque", handler(true))
		}
	}
	for _, route := range []struct{ path, disposition string }{{"print", "inline"}, {"download", "attachment"}} {
		r.GET(base+"/customers/{id}/statement/"+route.path, func(e *core.RequestEvent) error {
			return withDocumentPrintTenant(e, policy, auth.SectionCustomers, func(tx core.App, tenant *access.AuthorizedTenant, id int64) (reporting.DocumentPDF, string, error) {
				return reporting.CustomerStatementDocument(e.Request.Context(), tx, tenant, id, e.Request.URL.Query(), time.Now())
			}, route.disposition)
		})
	}
}

func withBillPaymentPrintTenant(e *core.RequestEvent, policy *access.Access, load func(core.App, *access.AuthorizedTenant, int64) (reporting.DocumentPDF, string, error), disposition string) error {
	e.Response.Header().Set("Cache-Control", "no-store")
	actor, err := policy.AuthenticateRequest(e.App, e)
	if err != nil {
		return access.ToAPIError(e, err)
	}
	tenant, err := policy.AuthorizeCompanyBySlug(e.App, actor, e.Request.PathValue("slug"), access.CompanyAuthOptions{
		AllowedAudiences: []access.ActorKind{access.ActorStaff},
	})
	if err != nil {
		return access.ToAPIError(e, err)
	}
	id, err := positivePublicID(e.Request.PathValue("id"))
	if err != nil {
		return e.NotFoundError("The requested document wasn't found.", nil)
	}
	_, err = e.App.FindFirstRecordByFilter(ledger.CollectionBillPayments,
		"company = {:company} && public_id = {:id} && deleted_at = ''",
		dbx.Params{"company": tenant.Company.Id, "id": id})
	if errors.Is(err, sql.ErrNoRows) {
		return e.NotFoundError("The requested document wasn't found.", nil)
	}
	if err != nil {
		return documentAPIError(e, err)
	}
	// Every bill-payments page is under Vendors in Laravel, whoever was paid.
	tenant, err = policy.AuthorizeSection(e.App, actor, e.Request.PathValue("slug"), auth.SectionVendors)
	if err != nil {
		return access.ToAPIError(e, err)
	}
	var doc reporting.DocumentPDF
	var filename string
	if err := e.App.RunInTransaction(func(tx core.App) error {
		current, err := policy.AuthorizeSection(tx, tenant.Principal, tenant.Company.GetString("slug"), auth.SectionVendors)
		if err != nil {
			return err
		}
		doc, filename, err = load(tx, current, id)
		return err
	}); err != nil {
		return documentAPIError(e, err)
	}
	var pdf bytes.Buffer
	if err := reporting.PrintDocumentPDF(&pdf, doc); err != nil {
		return err
	}
	filename = documentFilenameCharacters.ReplaceAllString(filename, "")
	e.Response.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": filename + ".pdf"}))
	return e.Stream(http.StatusOK, "application/pdf", &pdf)
}

func withDocumentPrintTenant(e *core.RequestEvent, policy *access.Access, section auth.Section, load func(core.App, *access.AuthorizedTenant, int64) (reporting.DocumentPDF, string, error), disposition string) error {
	tenant, err := authorizeSectionRoute(e, policy, section)
	if err != nil {
		return err
	}
	id, err := positivePublicID(e.Request.PathValue("id"))
	if err != nil {
		return e.NotFoundError("The requested document wasn't found.", nil)
	}
	var doc reporting.DocumentPDF
	var filename string
	if err := e.App.RunInTransaction(func(tx core.App) error {
		current, err := policy.AuthorizeSection(tx, tenant.Principal, tenant.Company.GetString("slug"), section)
		if err != nil {
			return err
		}
		doc, filename, err = load(tx, current, id)
		return err
	}); err != nil {
		return documentAPIError(e, err)
	}
	var pdf bytes.Buffer
	if err := reporting.PrintDocumentPDF(&pdf, doc); err != nil {
		return err
	}
	filename = documentFilenameCharacters.ReplaceAllString(filename, "")
	e.Response.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": filename + ".pdf"}))
	return e.Stream(http.StatusOK, "application/pdf", &pdf)
}

func loadDocumentPrint(app core.App, company *core.Record, spec documentPrintSpec, id int64, paymentCheque bool) (reporting.DocumentPDF, string, error) {
	var doc reporting.DocumentPDF
	record, err := app.FindFirstRecordByFilter(spec.collection, "company = {:company} && public_id = {:id} && deleted_at = ''",
		dbx.Params{"company": company.Id, "id": id})
	if errors.Is(err, sql.ErrNoRows) {
		return doc, "", ledger.ErrDocumentNotFound
	}
	if err != nil {
		return doc, "", err
	}
	switch {
	case spec.path == "bills" && record.GetString("bill_type") != "vendor",
		spec.path == "reimbursements" && record.GetString("bill_type") != "employee_reimbursement":
		return doc, "", ledger.ErrDocumentNotFound
	}
	doc = reporting.NewDocumentPDF(company, spec.title, record.GetString(spec.number))
	doc.LoadLogo(app, company)
	if doc.Number == "" {
		return doc, "", ledger.ErrDocumentNotFound
	}
	if currency := record.GetString("currency_code"); currency != "" {
		doc.Currency = currency
	}
	doc.Date = reporting.DocumentDate(record.GetString(spec.date))
	doc.Cheque = spec.path == "cheques" || paymentCheque

	lookup := func(collection, id string) (*core.Record, error) {
		return printRelatedRecord(app, company.Id, collection, id)
	}
	contactField := "contact"
	if spec.path == "cheques" {
		contactField = "payee_contact"
	}
	contact, err := lookup(ledger.CollectionContacts, record.GetString(contactField))
	if err != nil {
		return doc, "", err
	}
	doc.Recipient, doc.Address = reporting.DocumentContact(contact, "billing")
	switch spec.section {
	case auth.SectionCustomers:
		doc.RecipientLabel = "Bill To"
	case auth.SectionVendors:
		doc.RecipientLabel = "Vendor"
	case auth.SectionEmployees:
		doc.RecipientLabel = "Employee"
	}
	switch spec.path {
	case "receipts":
		doc.RecipientLabel = "Received From"
	case "bill-payments":
		doc.RecipientLabel = "Paid To"
		if record.GetString("payment_type") == "employee_reimbursement" {
			doc.Title = "Reimbursement Payment"
		}
	}
	if doc.Cheque {
		doc.RecipientLabel = "Pay to the order of"
		if value := record.GetString("payee_name"); value != "" {
			doc.Recipient = value
		}
		if address := reporting.DocumentAddress(record, "payee"); len(address) > 0 {
			doc.Address = address
		}
	}
	method, err := lookup("payment_methods", record.GetString("payment_method"))
	if err != nil {
		return doc, "", err
	}
	prefix := strings.ReplaceAll(strings.ToLower(doc.Title), " ", "-")
	switch spec.path {
	case "receipts":
		prefix = "receipt"
	case "bill-payments":
		prefix = "payment"
	}
	filename := prefix + "-" + doc.Number
	if paymentCheque {
		if method == nil || !method.GetBool("is_cheque") || record.GetString("reference") == "" {
			return doc, "", ledger.ErrDocumentNotFound
		}
		doc.Title, doc.Number = "Cheque", record.GetString("reference")
		filename = "cheque-" + doc.Number
	}
	if method != nil {
		doc.AddDetail("Payment Method", method.GetString("name"))
	}
	for _, field := range []struct{ field, label string }{
		{"due_date", "Due Date"}, {"expires_on", "Valid Until"}, {"expected_date", "Expected Date"}, {"ship_date", "Ship Date"},
	} {
		doc.AddDetail(field.label, reporting.DocumentDate(record.GetString(field.field)))
	}
	for _, field := range []struct{ field, label string }{
		{"customer_po", "Customer PO"}, {"vendor_reference", "Vendor Reference"}, {"reference", "Reference"},
		{"ship_via", "Ship Via"}, {"fob", "FOB"}, {"tracking_no", "Tracking Number"},
	} {
		doc.AddDetail(field.label, record.GetString(field.field))
	}
	for _, rel := range []struct{ field, collection, value, label string }{
		{"terms", "payment_terms", "name", "Terms"}, {"sales_rep", ledger.CollectionContacts, "display_name", "Sales Rep"},
		{"deposit_to_account", ledger.CollectionAccounts, "name", "Deposit To"}, {"paid_from_account", ledger.CollectionAccounts, "name", "Paid From"},
		{"bank_account", ledger.CollectionAccounts, "name", "Bank Account"},
	} {
		ref, err := lookup(rel.collection, record.GetString(rel.field))
		if err != nil {
			return doc, "", err
		}
		if ref != nil {
			doc.AddDetail(rel.label, ref.GetString(rel.value))
		}
	}
	switch spec.path {
	case "invoices", "sales-orders", "credit-memos":
		doc.ShipTo = reporting.DocumentAddress(contact, "shipping")
	case "purchase-orders":
		doc.ShipTo = strings.FieldsFunc(record.GetString("ship_to"), func(r rune) bool { return r == '\n' })
		if len(doc.ShipTo) == 0 {
			doc.ShipTo = doc.CompanyAddress
		}
	}
	for _, field := range []string{"customer_message", "vendor_message", "memo"} {
		if value := strings.TrimSpace(record.GetString(field)); value != "" {
			doc.Notes = append(doc.Notes, value)
		}
	}

	switch spec.path {
	case "receipts":
		err = printApplications(app, company.Id, spec, record, &doc, "invoice", ledger.CollectionInvoices, "invoice_no", "invoice_date")
	case "bill-payments":
		err = printApplications(app, company.Id, spec, record, &doc, "bill", ledger.CollectionBills, "bill_no", "bill_date")
	default:
		err = printDocumentLines(app, company.Id, spec, record, &doc)
	}
	if err != nil {
		return doc, "", err
	}
	if spec.path == "receipts" || spec.path == "bill-payments" || spec.path == "cheques" {
		doc.AddTotal("Total", record.GetInt64("amount_cents"))
		return doc, filename, nil
	}
	doc.AddTotal("Total", record.GetInt64("total_cents"))
	if spec.collection == ledger.CollectionInvoices || spec.collection == ledger.CollectionBills {
		paid, reconciled := record.GetInt64("amount_paid_cents"), record.GetInt64("reconciled_cents")
		if paid != 0 {
			doc.AddTotal("Amount Paid", paid)
		}
		if reconciled != 0 {
			doc.AddTotal("Reconciled", reconciled)
		}
		doc.AddTotal("Balance Due", record.GetInt64("total_cents")-paid-reconciled)
	}
	return doc, filename, nil
}

func printRelatedRecord(app core.App, company, collection, id string) (*core.Record, error) {
	if id == "" {
		return nil, nil
	}
	record, err := app.FindRecordById(collection, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if record.GetString("company") != company {
		return nil, nil
	}
	return record, nil
}

func printApplications(app core.App, company string, spec documentPrintSpec, record *core.Record, doc *reporting.DocumentPDF, targetField, targetTable, number, date string) error {
	applications, err := app.FindRecordsByFilter(spec.lines, "company = {:company} && "+spec.parent+" = {:doc}", "public_id",
		0, 0, dbx.Params{"company": company, "doc": record.Id})
	if err != nil {
		return err
	}
	doc.Columns = []reporting.DocumentColumn{{Label: "Document", Weight: 2}, {Label: "Date", Weight: 2}, {Label: "Description", Weight: 4}, {Label: "Amount Applied", Weight: 2, Numeric: true}}
	var applied int64
	for _, application := range applications {
		target, err := printRelatedRecord(app, company, targetTable, application.GetString(targetField))
		if err != nil {
			return err
		}
		amount := application.GetInt64("amount_cents")
		applied += amount
		row := []string{"", "", "", reporting.DocumentMoney(amount)}
		if target != nil {
			row[0], row[1], row[2] = target.GetString(number), reporting.DocumentDate(target.GetString(date)), target.GetString("memo")
		}
		doc.Rows = append(doc.Rows, row)
	}
	if open := record.GetInt64("amount_cents") - applied; open != 0 && !doc.Cheque {
		doc.AddTotal("Unapplied Amount", open)
	}
	return nil
}

func printDocumentLines(app core.App, company string, spec documentPrintSpec, record *core.Record, doc *reporting.DocumentPDF) error {
	lines, err := app.FindRecordsByFilter(spec.lines, "company = {:company} && "+spec.parent+" = {:doc}", "line_order,public_id",
		0, 0, dbx.Params{"company": company, "doc": record.Id})
	if err != nil {
		return err
	}
	if doc.Cheque {
		doc.Columns = []reporting.DocumentColumn{{Label: "Account", Weight: 3}, {Label: "Description", Weight: 5}, {Label: "Amount", Weight: 2, Numeric: true}}
		for _, line := range lines {
			account, err := printRelatedRecord(app, company, ledger.CollectionAccounts, line.GetString("account"))
			if err != nil {
				return err
			}
			var name string
			if account != nil {
				name = strings.TrimSpace(account.GetString("code") + " " + account.GetString("name"))
			}
			doc.Rows = append(doc.Rows, []string{name, line.GetString("description"), reporting.DocumentMoney(line.GetInt64("amount_cents") + line.GetInt64("tax_cents"))})
		}
		return nil
	}

	type taxTotal struct {
		label string
		cents int64
	}
	taxTotals := map[string]*taxTotal{}
	var taxOrder []string
	var taxSum int64
	doc.ConfigureLineColumns()
	for _, line := range lines {
		if doc.HideZeroQuantity && strings.Trim(line.GetString("quantity"), "-0.") == "" {
			continue
		}
		item, err := printRelatedRecord(app, company, ledger.CollectionItems, line.GetString("item"))
		if err != nil {
			return err
		}
		values := map[string]string{
			"description": line.GetString("description"), "quantity": reporting.DocumentQuantity(line.GetString("quantity")),
			"unit": reporting.DocumentMoney(line.GetInt64("unit_price_cents")), "date": reporting.DocumentDate(line.GetString("service_date")),
			"amount": reporting.DocumentMoney(line.GetInt64("line_subtotal_cents")),
		}
		if spec.path == "sales-receipts" {
			values["amount"] = reporting.DocumentMoney(line.GetInt64("line_total_cents"))
		}
		if item != nil {
			values["item"] = item.GetString("name")
		}
		for _, adjustment := range []struct{ field, label string }{{"line_discount_cents", "Discount"}, {"line_markup_cents", "Markup"}} {
			if cents := line.GetInt64(adjustment.field); cents != 0 {
				values["description"] = strings.TrimSpace(values["description"] + "\n" + adjustment.label + " " + reporting.DocumentMoney(cents))
			}
		}
		for _, tax := range []struct{ link, amount string }{{"tax_code", "line_tax_cents"}, {"secondary_tax_code", "secondary_tax_cents"}} {
			ref, err := printRelatedRecord(app, company, ledger.CollectionTaxCodes, line.GetString(tax.link))
			if err != nil {
				return err
			}
			if ref == nil {
				continue
			}
			values["tax"] = strings.TrimSpace(values["tax"] + " " + ref.GetString("code"))
			amount := line.GetInt64(tax.amount)
			if amount == 0 {
				continue
			}
			total := taxTotals[ref.Id]
			if total == nil {
				total = &taxTotal{label: printTaxLabel(ref)}
				taxTotals[ref.Id] = total
				taxOrder = append(taxOrder, ref.Id)
			}
			total.cents += amount
			taxSum += amount
		}
		doc.AddLine(values)
	}
	doc.AddTotal("Subtotal", record.GetInt64("subtotal_cents"))
	if discount := record.GetInt64("document_discount_cents"); discount != 0 {
		doc.AddTotal("Discount", -discount)
	}
	for _, id := range taxOrder {
		tax := taxTotals[id]
		doc.AddTotal(tax.label, tax.cents)
	}
	if other := record.GetInt64("tax_cents") - taxSum; other != 0 {
		doc.AddTotal("Tax", other)
	}
	return nil
}

var documentTaxPercentage = regexp.MustCompile(`(\d+(?:[.,]\d+)?)\s*%`)

func printTaxLabel(tax *core.Record) string {
	label := strings.TrimSpace(tax.GetString("name"))
	rate, err := strconv.ParseFloat(tax.GetString("rate"), 64)
	if err != nil {
		return label
	}
	for _, match := range documentTaxPercentage.FindAllStringSubmatch(label, -1) {
		if displayed, err := strconv.ParseFloat(strings.ReplaceAll(match[1], ",", "."), 64); err == nil && displayed == rate {
			return label
		}
	}
	text := fmt.Sprintf("%.2f", rate)
	if shown, _ := strconv.ParseFloat(text, 64); shown != rate {
		text = reporting.DocumentQuantity(fmt.Sprintf("%.4f", rate))
	}
	return strings.TrimSpace(label + " " + text + "%")
}
