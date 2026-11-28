package ledger

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func salesReceiptDepositValue(app core.App, company string, receipt *core.Record) (*core.Record, Cents, error) {
	number := receipt.GetString("sales_receipt_no")
	if receipt.GetString("company") != company || receipt.GetString("status") != "posted" || isRecordSoftDeleted(receipt) {
		return nil, 0, fmt.Errorf("%w: sales receipt %s is not available for deposit", ErrInvalidDocument, number)
	}
	account, err := app.FindRecordById(CollectionAccounts, receipt.GetString("deposit_to_account"))
	if err != nil || account.GetString("company") != company || account.GetString("subtype") != "undeposited_funds" {
		return nil, 0, fmt.Errorf("%w: sales receipt %s was not received into Undeposited Funds", ErrInvalidDocument, number)
	}
	amount := receipt.GetInt64("total_cents")
	if receipt.GetString("currency_code") != "" {
		amount = receipt.GetInt64("home_total_cents")
	}
	if amount <= 0 {
		return nil, 0, fmt.Errorf("%w: sales receipt %s has no posted home value", ErrInvalidDocument, number)
	}
	return account, Cents(amount), nil
}

func salesReceiptHoldingDeposit(app core.App, company, receiptID, exceptID string) (string, error) {
	var row struct {
		Number string `db:"deposit_no"`
	}
	err := app.DB().NewQuery(`
		SELECT d.deposit_no
		FROM deposit_lines l
		JOIN deposits d ON d.id = l.deposit AND d.company = l.company
		WHERE l.company = {:company} AND l.sales_receipt = {:receipt} AND d.id != {:except}
			AND d.status != 'voided' AND d.deleted_at = ''
		LIMIT 1
	`).Bind(dbx.Params{"company": company, "receipt": receiptID, "except": exceptID}).One(&row)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return row.Number, err
}

func ensureSalesReceiptUndeposited(app core.App, company string, receipt *core.Record) error {
	return ensureSalesReceiptDepositFree(app, company, receipt, "")
}

func ensureSalesReceiptDepositFree(app core.App, company string, receipt *core.Record, exceptID string) error {
	held, err := salesReceiptHoldingDeposit(app, company, receipt.Id, exceptID)
	if err != nil {
		return err
	}
	if held != "" {
		return fmt.Errorf("%w: sales receipt %s is on deposit %s. Remove it from the deposit or void the deposit first",
			ErrDocumentConflict, receipt.GetString("sales_receipt_no"), held)
	}
	return nil
}

func validateSalesReceiptDepositLines(app core.App, company, depositID string, lines []*core.Record) error {
	seen := make(map[string]bool)
	for _, line := range lines {
		id := line.GetString("sales_receipt")
		if id == "" {
			continue
		}
		if seen[id] {
			return fmt.Errorf("%w: a sales receipt appears more than once on this deposit", ErrInvalidDocument)
		}
		seen[id] = true
		receipt, err := app.FindRecordById(CollectionSalesReceipts, id)
		if err != nil {
			return fmt.Errorf("%w: sales receipt is unavailable", ErrInvalidDocument)
		}
		account, amount, err := salesReceiptDepositValue(app, company, receipt)
		if err != nil {
			return err
		}
		if account.Id != line.GetString("account") || int64(amount) != line.GetInt64("amount_cents") {
			return fmt.Errorf("%w: sales receipt deposit amount or account no longer matches", ErrDocumentConflict)
		}
		if err := ensureSalesReceiptDepositFree(app, company, receipt, depositID); err != nil {
			return err
		}
	}
	return nil
}

type UndepositedSalesReceipt struct {
	ID            int64  `db:"public_id" json:"id"`
	Number        string `db:"sales_receipt_no" json:"sales_receipt_no"`
	Date          string `db:"receipt_date" json:"receipt_date"`
	Contact       string `db:"contact_name" json:"contact_name"`
	PaymentMethod string `db:"payment_method" json:"payment_method"`
	Amount        Cents  `db:"amount_cents" json:"amount_cents"`
}

// UndepositedSalesReceipts returns sales a banking user may batch into a deposit
// for the caller's already-authorized company.
func UndepositedSalesReceipts(app core.App, company string) ([]UndepositedSalesReceipt, error) {
	rows := make([]UndepositedSalesReceipt, 0)
	err := app.DB().NewQuery(`
		SELECT r.public_id, r.sales_receipt_no, r.receipt_date,
			COALESCE(c.display_name, '') AS contact_name, COALESCE(m.name, '') AS payment_method,
			CASE WHEN r.currency_code = '' THEN r.total_cents ELSE r.home_total_cents END AS amount_cents
		FROM sales_receipts r
		JOIN accounts a ON a.id = r.deposit_to_account AND a.company = r.company
		LEFT JOIN contacts c ON c.id = r.contact AND c.company = r.company
		LEFT JOIN payment_methods m ON m.id = r.payment_method AND m.company = r.company
		WHERE r.company = {:company} AND r.status = 'posted' AND r.deleted_at = ''
			AND a.subtype = 'undeposited_funds'
			AND NOT EXISTS (
				SELECT 1 FROM deposit_lines l JOIN deposits d ON d.id = l.deposit AND d.company = l.company
				WHERE l.company = r.company AND l.sales_receipt = r.id AND d.status != 'voided' AND d.deleted_at = ''
			)
		ORDER BY r.receipt_date, r.public_id
	`).Bind(dbx.Params{"company": company}).All(&rows)
	return rows, err
}
