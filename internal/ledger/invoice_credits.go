package ledger

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// autoApplyCustomerCreditsInTx mirrors Laravel's InvoicePoster: when the
// company opts in, posting an invoice consumes the oldest unapplied customer
// receipts of the same contact (dated on or before the invoice) as payment
// applications. The GL is already correct — the receipts credited AR when they
// were posted — so this only attaches the existing credit to the invoice.
//
// Only home-currency invoices are eligible, and only home-currency receipts are
// consumed: a foreign receipt applied 1:1 to a home invoice (or a foreign
// receipt at a different locked rate) would corrupt the AR subledgers and skip
// realized FX gain/loss.
func autoApplyCustomerCreditsInTx(txApp core.App, company *core.Record, inv *core.Record) error {
	if inv.GetBool("is_opening_balance") {
		return nil
	}
	companyID := company.Id
	home := normalizedCompanyHomeCurrency(company)
	if effectiveBillCurrency(company, inv) != home {
		return nil
	}
	balance := inv.GetInt64("total_cents") - inv.GetInt64("amount_paid_cents") - inv.GetInt64("reconciled_cents")
	if balance <= 0 {
		return nil
	}
	type receiptRow struct {
		RecordID    string `db:"id"`
		AmountCents int64  `db:"amount_cents"`
	}
	var receipts []receiptRow
	if err := txApp.DB().NewQuery(`
		SELECT cr.id, cr.amount_cents
		FROM customer_receipts cr
		WHERE cr.company = {:company} AND cr.contact = {:contact}
		  AND cr.status = 'posted'
		  AND (cr.deleted_at = '' OR cr.deleted_at IS NULL)
		  AND cr.receipt_date <= {:date}
		  AND cr.amount_cents > 0
		  AND (cr.credit_memo = '' OR cr.credit_memo IS NULL)
		  AND (cr.refunded_receipt = '' OR cr.refunded_receipt IS NULL)
		  AND COALESCE(NULLIF(UPPER(TRIM(cr.currency_code)), ''), {:home}) = {:currency}
		ORDER BY cr.receipt_date, cr.public_id
	`).Bind(dbx.Params{
		"company": companyID, "contact": inv.GetString("contact"), "date": inv.GetString("invoice_date"),
		"home": home, "currency": home,
	}).All(&receipts); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if len(receipts) == 0 {
		return nil
	}
	col, err := txApp.FindCollectionByNameOrId(CollectionReceiptApplications)
	if err != nil {
		return err
	}
	newlyApplied := int64(0)
	for _, receipt := range receipts {
		if balance <= 0 {
			break
		}
		applied, err := receiptAppliedCents(txApp, companyID, receipt.RecordID)
		if err != nil {
			return err
		}
		refunded, err := refundedCentsFor(txApp, companyID, "refunded_receipt", receipt.RecordID)
		if err != nil {
			return err
		}
		unapplied := receipt.AmountCents - applied - refunded
		if unapplied <= 0 {
			continue
		}
		apply := min(unapplied, balance)
		publicID, err := NextSequence(txApp, "receipt_applications.public_id")
		if err != nil {
			return err
		}
		app := core.NewRecord(col)
		app.Set("public_id", publicID)
		app.Set("company", companyID)
		app.Set("customer_receipt", receipt.RecordID)
		app.Set("invoice", inv.Id)
		app.Set("amount_cents", apply)
		if err := txApp.Save(app); err != nil {
			return fmt.Errorf("apply customer credit: %w", err)
		}
		balance -= apply
		newlyApplied += apply
	}
	if newlyApplied == 0 {
		return nil
	}
	return recomputeInvoicePaymentStateInTx(txApp, companyID, inv.Id)
}
