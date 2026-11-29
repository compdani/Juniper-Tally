package reporting

import (
	"database/sql"
	"errors"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/ledger"
)

// PayrollChequeDocument builds the printable payroll cheque Laravel's
// PrintPayrollChequeController renders with ChequePdfRenderer. Like Laravel it
// refuses a cheque without a number and uses the employee's mailing address.
func PayrollChequeDocument(app core.App, company *core.Record, id int64) (DocumentPDF, string, error) {
	var doc DocumentPDF
	record, err := app.FindFirstRecordByFilter(ledger.CollectionPayrollCheques,
		"company = {:company} && public_id = {:id}",
		dbx.Params{"company": company.Id, "id": id})
	if errors.Is(err, sql.ErrNoRows) {
		return doc, "", ledger.ErrDocumentNotFound
	}
	if err != nil {
		return doc, "", err
	}
	number := strings.TrimSpace(record.GetString("cheque_no"))
	if number == "" {
		return doc, "", ledger.ErrDocumentNotFound
	}
	doc = NewDocumentPDF(company, "Cheque", number)
	doc.LoadLogo(app, company)
	doc.Cheque = true
	doc.Date = DocumentDate(record.GetString("cheque_date"))
	doc.Recipient = record.GetString("payee_name")
	doc.RecipientLabel = "Pay to the order of"
	if contact, err := app.FindRecordById(ledger.CollectionContacts, record.GetString("payee_contact")); err == nil {
		if doc.Recipient == "" {
			doc.Recipient = contact.GetString("display_name")
		}
		doc.Address = DocumentAddress(contact, "billing")
	}
	if bank, err := app.FindRecordById(ledger.CollectionAccounts, record.GetString("bank_account")); err == nil {
		doc.AddDetail("Bank Account", strings.TrimSpace(bank.GetString("code")+" — "+bank.GetString("name")))
	}
	doc.AddDetail("Memo", "Payroll cheque "+number)
	doc.AddTotal("Total", record.GetInt64("amount_cents"))
	filename := "payroll-cheque-" + DocumentFilenameCharacters.ReplaceAllString(number, "")
	return doc, filename, nil
}
