package web

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/reporting"
	"github.com/xuri/excelize/v2"
)

// registerBankReconciliationExportRoutes mounts the reconciliation CSV, XLSX
// and PDF downloads. Every export is tenant-scoped and uses the same detail
// snapshot as the screen.
func registerBankReconciliationExportRoutes(r *router.Router[*core.RequestEvent], policy *access.Access) {
	r.GET(bankReconciliationsPath+"/{id}/export/{format}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionBanking)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested reconciliation wasn't found.", nil)
		}
		format := strings.ToLower(strings.TrimSpace(e.Request.PathValue("format")))
		if format != "csv" && format != "xlsx" && format != "pdf" {
			return e.NotFoundError("The requested export wasn't found.", nil)
		}
		var detail BankReconciliationDetail
		err = e.App.RunInTransaction(func(tx core.App) error {
			txTenant, authErr := policy.AuthorizeInTx(tx, tenant.Principal, tenant.Company.Id, bankRecStaffAuthOptions())
			if authErr != nil {
				return authAuthError(e, authErr)
			}
			loaded, loadErr := buildBankRecDetail(e.Request.Context(), tx, txTenant.Company, id)
			if loadErr != nil {
				return loadErr
			}
			detail = loaded
			return nil
		})
		if err != nil {
			return bankRecAPIError(e, err)
		}
		base := reconciliationBaseFilename(detail)
		e.Response.Header().Set("Cache-Control", "no-store")
		e.Response.Header().Set("X-Content-Type-Options", "nosniff")
		switch format {
		case "csv":
			data, err := reconciliationCSV(detail)
			if err != nil {
				return e.InternalServerError("Couldn't build the reconciliation CSV.", err)
			}
			e.Response.Header().Set("Content-Type", "text/csv; charset=utf-8")
			e.Response.Header().Set("Content-Disposition", `attachment; filename="`+base+`.csv"`)
			e.Response.WriteHeader(http.StatusOK)
			_, err = e.Response.Write(data)
			return err
		case "xlsx":
			data, err := reconciliationXLSX(detail)
			if err != nil {
				return e.InternalServerError("Couldn't build the reconciliation workbook.", err)
			}
			e.Response.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
			e.Response.Header().Set("Content-Disposition", `attachment; filename="`+base+`.xlsx"`)
			e.Response.WriteHeader(http.StatusOK)
			_, err = e.Response.Write(data)
			return err
		default:
			doc, err := reconciliationPDF(tenant, detail)
			if err != nil {
				return e.InternalServerError("Couldn't build the reconciliation PDF.", err)
			}
			var buf bytes.Buffer
			if err := reporting.PrintDocumentPDF(&buf, doc); err != nil {
				return e.InternalServerError("Couldn't render the reconciliation PDF.", err)
			}
			e.Response.Header().Set("Content-Type", "application/pdf")
			e.Response.Header().Set("Content-Disposition", `inline; filename="`+base+`.pdf"`)
			e.Response.WriteHeader(http.StatusOK)
			_, err = e.Response.Write(buf.Bytes())
			return err
		}
	})

	r.GET(APIPrefix+"/companies/{slug}/banking/last-account", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionBanking)
		if err != nil {
			return err
		}
		accountID := readLastBankAccount(e.App, tenant.Principal.ActorID, tenant.Company.Id)
		return e.JSON(http.StatusOK, map[string]any{"account_id": accountID})
	})
	r.PUT(APIPrefix+"/companies/{slug}/banking/last-account", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionBanking)
		if err != nil {
			return err
		}
		var body struct {
			AccountID int64 `json:"account_id"`
		}
		if err := decodeStrictJSON(e, &body); err != nil {
			return err
		}
		if body.AccountID <= 0 {
			return e.BadRequestError("Choose a valid bank account.", nil)
		}
		account, err := e.App.FindFirstRecordByFilter(ledger.CollectionAccounts,
			"company = {:company} && public_id = {:id} && deleted_at = '' && is_active = true && (subtype = 'bank' || subtype = 'credit_card')",
			dbxParams("company", tenant.Company.Id, "id", body.AccountID))
		if err != nil {
			return e.NotFoundError("The requested account wasn't found.", nil)
		}
		_ = account
		if err := saveLastBankAccount(e.App, tenant.Principal.ActorID, tenant.Company.Id, body.AccountID); err != nil {
			return e.InternalServerError("Couldn't remember the bank account.", err)
		}
		return e.JSON(http.StatusOK, map[string]any{"account_id": body.AccountID})
	})
}

func dbxParams(kv ...any) dbx.Params {
	params := dbx.Params{}
	for i := 0; i+1 < len(kv); i += 2 {
		key, _ := kv[i].(string)
		params[key] = kv[i+1]
	}
	return params
}

func authAuthError(e *core.RequestEvent, err error) error { return access.ToAPIError(e, err) }

func reconciliationBaseFilename(detail BankReconciliationDetail) string {
	code := strings.ReplaceAll(strings.TrimSpace(detail.AccountCode), " ", "-")
	name := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(detail.AccountName), " ", "-"))
	if code == "" {
		code = "account"
	}
	if name == "" {
		name = "account"
	}
	return "reconciliation-" + code + "-" + name + "-" + detail.StatementDate
}

func reconciliationAmount(cents ledger.Cents) string {
	sign := ""
	value := int64(cents)
	if value < 0 {
		sign = "-"
		value = -value
	}
	return fmt.Sprintf("%s%d.%02d", sign, value/100, value%100)
}

func reconciliationCSV(detail BankReconciliationDetail) ([]byte, error) {
	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	write := func(row ...string) { _ = writer.Write(row) }
	write("Account", detail.AccountCode+" — "+detail.AccountName)
	if detail.ForeignCurrency != "" {
		write("Currency", detail.ForeignCurrency)
	}
	write("Statement date", detail.StatementDate)
	write("Status", detail.Status)
	write("Completed at", detail.CompletedAt)
	write("Completed by", detail.CompletedByName)
	write()
	write("Summary")
	write("Beginning balance", "", "", "", "", reconciliationAmount(detail.BeginningBalanceCents))
	write("Ending balance", "", "", "", "", reconciliationAmount(detail.EndingBalanceCents))
	write("Service charge", "", "", "", "", reconciliationAmount(detail.ServiceChargeCents))
	write("Interest earned", "", "", "", "", reconciliationAmount(detail.InterestEarnedCents))
	write(fmt.Sprintf("Cleared deposits (%d)", detail.DepositsCount), "", "", "", "", reconciliationAmount(detail.DepositsTotalCents))
	write(fmt.Sprintf("Cleared payments (%d)", detail.PaymentsCount), "", "", "", "", reconciliationAmount(detail.PaymentsTotalCents))
	write("Cleared balance", "", "", "", "", reconciliationAmount(detail.ClearedBalanceCents))
	write("Difference", "", "", "", "", reconciliationAmount(detail.DifferenceCents))
	write()
	write("Deposits and Other Credits")
	write("Date", "Entry #", "Memo", "", "", "Amount")
	for _, line := range detail.Deposits {
		write(line.EntryDate, line.EntryNo, line.Memo, "", "", reconciliationAmount(line.AmountCents))
	}
	write("Subtotal", "", "", "", "", reconciliationAmount(detail.DepositsTotalCents))
	write()
	write("Cheques and Payments")
	write("Date", "Entry #", "Memo", "", "", "Amount")
	for _, line := range detail.Payments {
		write(line.EntryDate, line.EntryNo, line.Memo, "", "", reconciliationAmount(line.AmountCents))
	}
	write("Subtotal", "", "", "", "", reconciliationAmount(detail.PaymentsTotalCents))
	writer.Flush()
	return buf.Bytes(), writer.Error()
}

func reconciliationXLSX(detail BankReconciliationDetail) ([]byte, error) {
	book := excelize.NewFile()
	sheet := "Reconciliation"
	book.SetSheetName("Sheet1", sheet)
	row := 1
	write := func(values ...any) {
		for col, value := range values {
			cell, _ := excelize.CoordinatesToCellName(col+1, row)
			book.SetCellValue(sheet, cell, value)
		}
		row++
	}
	write("Bank Reconciliation", detail.AccountCode+" — "+detail.AccountName)
	write("Statement date", detail.StatementDate)
	write("Status", detail.Status)
	write()
	write("Summary")
	write("Beginning balance", reconciliationAmount(detail.BeginningBalanceCents))
	write("Ending balance", reconciliationAmount(detail.EndingBalanceCents))
	write("Service charge", reconciliationAmount(detail.ServiceChargeCents))
	write("Interest earned", reconciliationAmount(detail.InterestEarnedCents))
	write(fmt.Sprintf("Cleared deposits (%d)", detail.DepositsCount), reconciliationAmount(detail.DepositsTotalCents))
	write(fmt.Sprintf("Cleared payments (%d)", detail.PaymentsCount), reconciliationAmount(detail.PaymentsTotalCents))
	write("Cleared balance", reconciliationAmount(detail.ClearedBalanceCents))
	write("Difference", reconciliationAmount(detail.DifferenceCents))
	write()
	write("Deposits and Other Credits")
	write("Date", "Entry #", "Memo", "Amount")
	for _, line := range detail.Deposits {
		write(line.EntryDate, line.EntryNo, line.Memo, reconciliationAmount(line.AmountCents))
	}
	write("Subtotal", "", "", reconciliationAmount(detail.DepositsTotalCents))
	write()
	write("Cheques and Payments")
	write("Date", "Entry #", "Memo", "Amount")
	for _, line := range detail.Payments {
		write(line.EntryDate, line.EntryNo, line.Memo, reconciliationAmount(line.AmountCents))
	}
	write("Subtotal", "", "", reconciliationAmount(detail.PaymentsTotalCents))
	var buf bytes.Buffer
	if err := book.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func reconciliationPDF(tenant *access.AuthorizedTenant, detail BankReconciliationDetail) (reporting.DocumentPDF, error) {
	doc := reporting.NewDocumentPDF(tenant.Company, "Bank Reconciliation", detail.AccountCode+" "+detail.StatementDate)
	doc.AddDetail("Account", detail.AccountCode+" — "+detail.AccountName)
	doc.AddDetail("Statement date", detail.StatementDate)
	doc.AddDetail("Status", detail.Status)
	doc.Columns = []reporting.DocumentColumn{
		{Label: "Date", Weight: 1.4},
		{Label: "Entry #", Weight: 1.4},
		{Label: "Memo", Weight: 4},
		{Label: "Deposits", Weight: 1.6, Numeric: true},
		{Label: "Payments", Weight: 1.6, Numeric: true},
	}
	for _, line := range detail.Deposits {
		doc.Rows = append(doc.Rows, []string{line.EntryDate, line.EntryNo, line.Memo, reconciliationAmount(line.AmountCents), ""})
	}
	doc.AddTotal("Cleared deposits", int64(detail.DepositsTotalCents))
	for _, line := range detail.Payments {
		doc.Rows = append(doc.Rows, []string{line.EntryDate, line.EntryNo, line.Memo, "", reconciliationAmount(line.AmountCents)})
	}
	doc.AddTotal("Cleared payments", int64(detail.PaymentsTotalCents))
	doc.AddTotal("Cleared balance", int64(detail.ClearedBalanceCents))
	doc.AddTotal("Difference", int64(detail.DifferenceCents))
	return doc, nil
}

const lastBankAccountPreferenceKey = "banking.last_account"

func readLastBankAccount(app core.App, userID, companyID string) int64 {
	record, err := app.FindFirstRecordByFilter(auth.CollectionUserPreferences,
		"user = {:user} && company = {:company} && pref_key = {:key}",
		dbxParams("user", userID, "company", companyID, "key", lastBankAccountPreferenceKey))
	if err != nil {
		return 0
	}
	raw := record.GetString("value")
	var payload struct {
		AccountID int64 `json:"account_id"`
	}
	if json.Unmarshal([]byte(raw), &payload) == nil && payload.AccountID > 0 {
		return payload.AccountID
	}
	if id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil && id > 0 {
		return id
	}
	return 0
}

func saveLastBankAccount(app core.App, userID, companyID string, accountID int64) error {
	record, err := app.FindFirstRecordByFilter(auth.CollectionUserPreferences,
		"user = {:user} && company = {:company} && pref_key = {:key}",
		dbxParams("user", userID, "company", companyID, "key", lastBankAccountPreferenceKey))
	if err != nil {
		collection, colErr := app.FindCachedCollectionByNameOrId(auth.CollectionUserPreferences)
		if colErr != nil {
			return colErr
		}
		record = core.NewRecord(collection)
		record.Set("user", userID)
		record.Set("company", companyID)
		record.Set("pref_key", lastBankAccountPreferenceKey)
	}
	record.Set("value", map[string]any{"account_id": accountID})
	return app.Save(record)
}
