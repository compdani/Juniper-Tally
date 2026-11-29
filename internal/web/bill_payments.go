package web

import (
	"fmt"
	"net/http"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
)

// RegisterBillPaymentPageRoutes mounts the staff Vendors screens behind
// bill-payments.index/create/edit/show/batch. The create, update and batch
// writes run through the ledger service so posting invariants stay in one
// place.
func RegisterBillPaymentPageRoutes(r *router.Router[*core.RequestEvent], policy *access.Access, service *ledger.Service) {
	base := APIPrefix + "/companies/{slug}"
	payments := base + "/bill-payments"

	r.GET(payments, func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionVendors)
		if err != nil {
			return err
		}
		query := e.Request.URL.Query()
		filter := "company = {:company} && deleted_at = ''"
		params := dbx.Params{"company": tenant.Company.Id}
		if status := strings.TrimSpace(query.Get("status")); status != "" && status != "all" {
			filter += " && status = {:status}"
			params["status"] = status
		}
		if contact := strings.TrimSpace(query.Get("contact_id")); contact != "" {
			id, err := positivePublicID(contact)
			if err != nil {
				return e.BadRequestError("Choose a valid payee.", nil)
			}
			contactRec, err := findContactByPublicID(e.App, tenant.Company.Id, id)
			if err != nil {
				return e.NotFoundError("The requested payee wasn't found.", nil)
			}
			filter += " && contact = {:contact}"
			params["contact"] = contactRec.Id
		}
		if search := strings.TrimSpace(query.Get("q")); search != "" {
			filter += " && (payment_no ~ {:search} || reference ~ {:search} || memo ~ {:search}"
			params["search"] = search
			for i, contactID := range relatedContactRecordIDs(e.App, tenant.Company.Id, search) {
				key := fmt.Sprintf("qcontact%d", i)
				filter += " || contact = {:" + key + "}"
				params[key] = contactID
			}
			filter += ")"
		}
		page := parseListPage(query)
		sort := parseListSort(query, map[string]string{
			"payment_no": "payment_no", "payment_date": "payment_date", "status": "status",
			"amount": "amount_cents", "payee": "contact.display_name", "reference": "reference",
		}, "payment_date", "desc")
		total, err := countRecordsByFilter(e.App, ledger.CollectionBillPayments, filter, params)
		if err != nil {
			return e.InternalServerError("Couldn't count bill payments.", err)
		}
		records, err := e.App.FindRecordsByFilter(ledger.CollectionBillPayments, filter, sort+",-public_id", page.Limit, page.Offset, params)
		if err != nil {
			return e.InternalServerError("Couldn't load bill payments.", err)
		}
		items := make([]map[string]any, 0, len(records))
		for _, record := range records {
			row, err := billPaymentRowForList(e.App, tenant.Company.Id, record)
			if err != nil {
				return documentAPIError(e, err)
			}
			items = append(items, row)
		}
		return e.JSON(http.StatusOK, map[string]any{"items": items, "meta": paginationMeta(page, total)})
	})

	r.GET(payments+"/options", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionVendors)
		if err != nil {
			return err
		}
		query := e.Request.URL.Query()
		role := strings.TrimSpace(query.Get("role"))
		if role != "employee" {
			role = "vendor"
		}
		contactField := "is_vendor = true"
		if role == "employee" {
			contactField = "is_employee = true"
		}
		contacts, err := e.App.FindRecordsByFilter(ledger.CollectionContacts,
			"company = {:company} && deleted_at = '' && is_active = true && "+contactField,
			"display_name", 500, 0, dbx.Params{"company": tenant.Company.Id})
		if err != nil {
			return e.InternalServerError("Couldn't load payees.", err)
		}
		contactItems := make([]map[string]any, 0, len(contacts))
		for _, contact := range contacts {
			contactItems = append(contactItems, map[string]any{
				"id":           contact.GetInt64("public_id"),
				"record_id":    contact.Id,
				"display_name": contact.GetString("display_name"),
				"account_no":   contact.GetString("account_no"),
			})
		}
		accounts, err := e.App.FindRecordsByFilter(ledger.CollectionAccounts,
			"company = {:company} && deleted_at = '' && is_active = true && (subtype = 'bank' || subtype = 'credit_card')",
			"code", 500, 0, dbx.Params{"company": tenant.Company.Id})
		if err != nil {
			return e.InternalServerError("Couldn't load bank accounts.", err)
		}
		accountItems := make([]map[string]any, 0, len(accounts))
		for _, account := range accounts {
			accountItems = append(accountItems, map[string]any{
				"id":    account.GetInt64("public_id"),
				"code":  account.GetString("code"),
				"name":  account.GetString("name"),
				"label": account.GetString("code") + " — " + account.GetString("name"),
			})
		}
		methods, err := e.App.FindRecordsByFilter("payment_methods",
			"company = {:company} && is_active = true", "name", 200, 0, dbx.Params{"company": tenant.Company.Id})
		if err != nil {
			return e.InternalServerError("Couldn't load payment methods.", err)
		}
		methodItems := make([]map[string]any, 0, len(methods))
		for _, method := range methods {
			methodItems = append(methodItems, map[string]any{
				"id":        method.GetInt64("public_id"),
				"name":      method.GetString("name"),
				"is_cheque": method.GetBool("is_cheque"),
				"is_active": method.GetBool("is_active"),
				"updated":   method.GetString("updated"),
			})
		}
		if rawContact := strings.TrimSpace(query.Get("contact_id")); rawContact != "" {
			contactID, parseErr := positivePublicID(rawContact)
			if parseErr != nil {
				return e.BadRequestError("Choose a valid payee.", nil)
			}
			if _, findErr := findContactByPublicID(e.App, tenant.Company.Id, contactID); findErr != nil {
				return e.NotFoundError("The requested payee wasn't found.", nil)
			}
		}
		bills, err := openBillsForPaymentPage(e.App, tenant.Company.Id, role, query.Get("contact_id"))
		if err != nil {
			return e.InternalServerError("Couldn't load open bills.", err)
		}
		home := strings.ToUpper(strings.TrimSpace(tenant.Company.GetString("currency_code")))
		if home == "" {
			home = "USD"
		}
		nextPayment, err := ledger.PeekSequence(e.App, "company:"+tenant.Company.Id+":bill_payment_no")
		if err != nil {
			return e.InternalServerError("Couldn't allocate the next payment number.", err)
		}
		return e.JSON(http.StatusOK, map[string]any{
			"contacts":           contactItems,
			"accounts":           accountItems,
			"payment_methods":    methodItems,
			"open_bills":         bills,
			"home_currency_code": home,
			"next_payment_no":    fmt.Sprintf("PAY-%06d", nextPayment),
		})
	})

	r.GET(payments+"/{id}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionVendors)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested payment wasn't found.", nil)
		}
		record, err := findCompanyPayment(e.App, tenant.Company.Id, id)
		if err != nil {
			return e.NotFoundError("The requested payment wasn't found.", nil)
		}
		detail, err := billPaymentDetailForPage(e.App, tenant.Company.Id, record)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusOK, detail)
	})

	r.POST(payments+"/batch", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionVendors)
		if err != nil {
			return err
		}
		var input billPaymentBatchInput
		if err := decodeStrictJSON(e, &input); err != nil {
			return err
		}
		result, err := service.SaveBillPaymentBatch(e.Request.Context(), tenant.Principal, tenant.Company.Id, input.toLedger())
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusCreated, map[string]any{"payments": result, "count": len(result)})
	})
}

type billPaymentBatchRow struct {
	BillID      int64        `json:"bill_id"`
	AmountCents ledger.Cents `json:"amount_cents"`
}

type billPaymentBatchInput struct {
	PaymentDate       string                `json:"payment_date"`
	PaidFromAccountID int64                 `json:"paid_from_account_id"`
	PaymentMethodID   int64                 `json:"payment_method_id"`
	Memo              string                `json:"memo"`
	Rows              []billPaymentBatchRow `json:"rows"`
}

func (input billPaymentBatchInput) toLedger() ledger.BillPaymentBatchInput {
	rows := make([]ledger.BillPaymentBatchRow, 0, len(input.Rows))
	for _, row := range input.Rows {
		rows = append(rows, ledger.BillPaymentBatchRow{BillID: row.BillID, AmountCents: row.AmountCents})
	}
	return ledger.BillPaymentBatchInput{
		PaymentDate:       input.PaymentDate,
		PaidFromAccountID: input.PaidFromAccountID,
		PaymentMethodID:   input.PaymentMethodID,
		Memo:              input.Memo,
		Rows:              rows,
	}
}

// saveAndPostStaffBillPayment writes and posts one staff bill payment in a
// single transaction, matching Laravel BillPaymentPoster's create-then-post.
func saveAndPostStaffBillPayment(e *core.RequestEvent, policy *access.Access, tenant *access.AuthorizedTenant, input ledger.BillPaymentInput) error {
	var result ledger.BillPaymentResult
	err := e.App.RunInTransaction(func(tx core.App) error {
		var finish func(core.App) error
		if input.ID != 0 {
			record, err := tx.FindFirstRecordByFilter(ledger.CollectionBillPayments,
				"company = {:company} && public_id = {:id} && deleted_at = ''",
				dbx.Params{"company": tenant.Company.Id, "id": input.ID})
			if err != nil {
				return err
			}
			finish, err = beginStaffActionLease(e, tx, tenant, ledger.CollectionBillPayments, record.Id)
			if err != nil {
				return err
			}
		}
		service := ledger.NewService(tx, policy)
		saved, err := service.SaveBillPayment(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
		if err != nil {
			return err
		}
		if saved.Status == "posted" {
			result = saved
		} else {
			result, err = service.PostBillPayment(e.Request.Context(), tenant.Principal, tenant.Company.Id, saved.ID)
			if err != nil {
				return err
			}
		}
		if finish != nil {
			return finish(tx)
		}
		return nil
	})
	if err != nil {
		return staffActionLeaseError(e, err)
	}
	return e.JSON(http.StatusOK, result)
}

func findContactByPublicID(app core.App, companyID string, id int64) (*core.Record, error) {
	return app.FindFirstRecordByFilter(ledger.CollectionContacts,
		"company = {:company} && public_id = {:id} && deleted_at = ''",
		dbx.Params{"company": companyID, "id": id})
}

func findCompanyPayment(app core.App, companyID string, id int64) (*core.Record, error) {
	return app.FindFirstRecordByFilter(ledger.CollectionBillPayments,
		"company = {:company} && public_id = {:id} && deleted_at = ''",
		dbx.Params{"company": companyID, "id": id})
}

func billPaymentRowForList(app core.App, companyID string, record *core.Record) (map[string]any, error) {
	contactName := ""
	if contact, err := app.FindRecordById(ledger.CollectionContacts, record.GetString("contact")); err == nil {
		contactName = contact.GetString("display_name")
	}
	accountName := ""
	if account, err := app.FindRecordById(ledger.CollectionAccounts, record.GetString("paid_from_account")); err == nil {
		accountName = account.GetString("code") + " — " + account.GetString("name")
	}
	return map[string]any{
		"id":                     record.GetInt64("public_id"),
		"record_id":              record.Id,
		"payment_no":             record.GetString("payment_no"),
		"payment_type":           record.GetString("payment_type"),
		"contact_id":             lookupPublicID(app, ledger.CollectionContacts, record.GetString("contact")),
		"contact_name":           contactName,
		"payment_date":           record.GetString("payment_date"),
		"paid_from_account_id":   lookupPublicID(app, ledger.CollectionAccounts, record.GetString("paid_from_account")),
		"paid_from_account_name": accountName,
		"amount_cents":           record.GetInt64("amount_cents"),
		"currency_code":          strings.ToUpper(strings.TrimSpace(record.GetString("currency_code"))),
		"reference":              record.GetString("reference"),
		"memo":                   record.GetString("memo"),
		"status":                 record.GetString("status"),
		"journal_entry_id":       lookupPublicID(app, ledger.CollectionJournalEntries, record.GetString("journal_entry")),
		"updated":                record.GetString("updated"),
	}, nil
}

func billPaymentDetailForPage(app core.App, companyID string, record *core.Record) (map[string]any, error) {
	row, err := billPaymentRowForList(app, companyID, record)
	if err != nil {
		return nil, err
	}
	methodName := ""
	isCheque := false
	if method, err := app.FindRecordById("payment_methods", record.GetString("payment_method")); err == nil {
		methodName = method.GetString("name")
		isCheque = method.GetBool("is_cheque")
	}
	row["payment_method_id"] = lookupPublicID(app, "payment_methods", record.GetString("payment_method"))
	row["payment_method_name"] = methodName
	row["is_cheque"] = isCheque
	row["has_home_amount_cents"] = record.GetBool("has_home_amount_cents")
	row["home_amount_cents"] = record.GetInt64("home_amount_cents")
	row["funding_currency_code"] = record.GetString("funding_currency_code")
	row["funding_amount_cents"] = record.GetInt64("funding_amount_cents")
	row["funding_fx_rate"] = record.GetString("funding_fx_rate")
	row["fx_rate"] = record.GetString("fx_rate")
	applications := make([]map[string]any, 0)
	apps, err := app.FindRecordsByFilter(ledger.CollectionBillPaymentApplications,
		"company = {:company} && bill_payment = {:payment}", "public_id", 200, 0,
		dbx.Params{"company": companyID, "payment": record.Id})
	if err != nil {
		return nil, err
	}
	for _, application := range apps {
		billNo := ""
		billDate := ""
		dueDate := ""
		billID := lookupPublicID(app, ledger.CollectionBills, application.GetString("bill"))
		if bill, err := app.FindRecordById(ledger.CollectionBills, application.GetString("bill")); err == nil {
			billNo = bill.GetString("bill_no")
			billDate = bill.GetString("bill_date")
			dueDate = bill.GetString("due_date")
		}
		applications = append(applications, map[string]any{
			"bill_id":      billID,
			"bill_no":      billNo,
			"bill_date":    billDate,
			"due_date":     dueDate,
			"amount_cents": application.GetInt64("amount_cents"),
		})
	}
	row["applications"] = applications
	return row, nil
}

func openBillsForPaymentPage(app core.App, companyID, role, contactRaw string) ([]map[string]any, error) {
	billType := "vendor"
	if role == "employee" {
		billType = "employee_reimbursement"
	}
	filter := "company = {:company} && deleted_at = '' && bill_type = {:bill_type} && (status = 'posted' || status = 'partial')"
	params := dbx.Params{"company": companyID, "bill_type": billType}
	if strings.TrimSpace(contactRaw) != "" {
		id, err := positivePublicID(strings.TrimSpace(contactRaw))
		if err != nil {
			return nil, err
		}
		contact, err := findContactByPublicID(app, companyID, id)
		if err != nil {
			return nil, err
		}
		if role == "employee" && !contact.GetBool("is_employee") || role == "vendor" && !contact.GetBool("is_vendor") {
			return []map[string]any{}, nil
		}
		filter += " && contact = {:contact}"
		params["contact"] = contact.Id
	}
	records, err := app.FindRecordsByFilter(ledger.CollectionBills, filter, "contact,due_date", 500, 0, params)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(records))
	for _, bill := range records {
		balance := bill.GetInt64("total_cents") - bill.GetInt64("amount_paid_cents") - bill.GetInt64("reconciled_cents")
		if balance <= 0 {
			continue
		}
		contactID := lookupPublicID(app, ledger.CollectionContacts, bill.GetString("contact"))
		contactName := ""
		if contact, err := app.FindRecordById(ledger.CollectionContacts, bill.GetString("contact")); err == nil {
			contactName = contact.GetString("display_name")
		}
		items = append(items, map[string]any{
			"bill_id":       bill.GetInt64("public_id"),
			"contact_id":    contactID,
			"vendor_name":   contactName,
			"bill_no":       bill.GetString("bill_no"),
			"bill_date":     bill.GetString("bill_date"),
			"due_date":      bill.GetString("due_date"),
			"balance_cents": balance,
			"currency_code": bill.GetString("currency_code"),
		})
	}
	return items, nil
}

func nextDocumentNumber(app core.App, companyID, collection, field, prefix string) string {
	// Suggestions come from the shared allocator, never a text MAX scan. The
	// save still allocates the authoritative number inside its transaction.
	scope := ""
	switch {
	case collection == ledger.CollectionBillPayments && field == "payment_no":
		scope = "bill_payment_no"
	case collection == ledger.CollectionAssets && field == "asset_no":
		scope = "asset_no"
	case collection == ledger.CollectionTaxReturns && field == "tax_return_no":
		scope = "tax_return_no"
	case collection == ledger.CollectionTaxReturnPayments && field == "payment_no":
		scope = "tax_return_payment_no"
	case collection == ledger.CollectionCheques && field == "cheque_no":
		scope = "cheque_no"
	default:
		return ""
	}
	next, err := ledger.PeekSequence(app, "company:"+companyID+":"+scope)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s-%06d", prefix, next)
}

func lookupPublicID(app core.App, collection, recordID string) int64 {
	if recordID == "" {
		return 0
	}
	record, err := app.FindRecordById(collection, recordID)
	if err != nil {
		return 0
	}
	return record.GetInt64("public_id")
}

// relatedContactRecordIDs resolves a name search to company contact record IDs
// so list filters can avoid a relation join in the CountRecords query.
func relatedContactRecordIDs(app core.App, companyID, search string) []string {
	contacts, err := app.FindRecordsByFilter(ledger.CollectionContacts,
		"company = {:company} && deleted_at = '' && display_name ~ {:search}",
		"public_id", 200, 0, dbx.Params{"company": companyID, "search": search})
	if err != nil {
		return nil
	}
	ids := make([]string, 0, len(contacts))
	for _, contact := range contacts {
		ids = append(ids, contact.Id)
	}
	return ids
}
