package ledger

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
)

// SalesReceiptRefundInput gives back a whole sales receipt. ContactID is only
// for a cash sale: a credit memo has to name a customer.
type SalesReceiptRefundInput struct {
	Method             string `json:"method"`
	RefundDate         string `json:"refund_date"`
	DepositToAccountID int64  `json:"deposit_to_account_id,omitempty"`
	BankAccountID      int64  `json:"bank_account_id,omitempty"`
	PaymentMethodID    int64  `json:"payment_method_id,omitempty"`
	Reference          string `json:"reference,omitempty"`
	ContactID          int64  `json:"contact_id,omitempty"`
}

// SalesReceiptRefund is the live credit memo that refunded a sales receipt and
// the money paid out against it.
type SalesReceiptRefund struct {
	CreditMemoID   int64    `json:"credit_memo_id"`
	CreditMemoNo   string   `json:"credit_memo_no"`
	CreditMemoDate string   `json:"credit_memo_date"`
	Refunds        []Refund `json:"refunds"`
}

// RefundSalesReceipt posts a credit memo for everything on a posted sales
// receipt and pays it back by card or draft check, in one transaction. The
// sale keeps its own posting, so a receipt that was already deposited can be
// refunded too.
func (s *Service) RefundSalesReceipt(ctx context.Context, actor *access.Principal, company string, id int64, input SalesReceiptRefundInput) (SalesReceiptResult, error) {
	return s.runSalesReceipt(ctx, actor, company, func(app core.App, tenant *access.AuthorizedTenant) (*core.Record, error) {
		refund := CustomerRefundInput{
			Method: input.Method, RefundDate: input.RefundDate,
			DepositToAccountID: input.DepositToAccountID, BankAccountID: input.BankAccountID,
			PaymentMethodID: input.PaymentMethodID, Reference: input.Reference,
		}
		receipt, err := findCompanyRecordByPublicID(app, CollectionSalesReceipts, company, id)
		if err != nil {
			return nil, err
		}
		if receipt.GetString("status") != "posted" {
			return nil, fmt.Errorf("%w: only a posted sales receipt can be refunded", ErrDocumentConflict)
		}
		if err := ensureSalesReceiptNotRefunded(app, company, receipt); err != nil {
			return nil, err
		}
		refund.AmountCents = receipt.GetInt64("total_cents")
		if refund.AmountCents <= 0 {
			return nil, fmt.Errorf("%w: this sales receipt has nothing to refund. Void it instead", ErrInvalidDocument)
		}
		date, err := validateCustomerRefund(&refund)
		if err != nil {
			return nil, err
		}
		if string(date) < receipt.GetString("receipt_date") {
			return nil, fmt.Errorf("%w: a refund can't be dated before the sales receipt (%s)", ErrInvalidDocument, receipt.GetString("receipt_date"))
		}
		memo, err := creditSalesReceiptInTx(ctx, app, tenant, receipt, date, input.ContactID)
		if err != nil {
			return nil, err
		}
		refund.CreditMemoID = memo.GetInt64("public_id")
		refund.Memo = "Refund of sales receipt " + receipt.GetString("sales_receipt_no")
		if _, err := refundCustomerCreditInTx(ctx, app, tenant, refund, date); err != nil {
			return nil, err
		}
		return receipt, nil
	})
}

// creditSalesReceiptInTx copies the receipt's stored amounts, not today's tax
// rates or item prices, so the credit always equals what was charged.
func creditSalesReceiptInTx(ctx context.Context, app core.App, tenant *access.AuthorizedTenant, receipt *core.Record, date DateOnly, contactID int64) (*core.Record, error) {
	company := tenant.Company
	contact, err := salesReceiptRefundContact(app, company, receipt, contactID)
	if err != nil {
		return nil, err
	}
	saved, err := loadDocLineRecords(app, company.Id, CollectionSalesReceiptLines, salesReceiptSource, receipt.Id)
	if err != nil {
		return nil, err
	}
	lines := make([]validatedDocLine, 0, len(saved))
	for i, row := range saved {
		account, err := app.FindRecordById(CollectionAccounts, row.GetString("account"))
		if err != nil {
			return nil, err
		}
		line := validatedDocLine{
			account: account, accountPubID: account.GetInt64("public_id"),
			description: row.GetString("description"), serviceDate: row.GetString("service_date"),
			quantity: row.GetString("quantity"), unitPrice: Cents(row.GetInt64("unit_price_cents")),
			lineSubtotal: Cents(row.GetInt64("line_subtotal_cents")), lineTax: Cents(row.GetInt64("line_tax_cents")),
			secondaryTax: Cents(row.GetInt64("secondary_tax_cents")), lineTotal: Cents(row.GetInt64("line_total_cents")),
			lineOrder: i, itemRecordID: row.GetString("item"),
			taxCodeRecordID: row.GetString("tax_code"), secondaryTaxRecord: row.GetString("secondary_tax_code"),
			classRecordID: row.GetString("class"), locationRecordID: row.GetString("location"), fundRecordID: row.GetString("fund"),
			discountCents: Cents(row.GetInt64("line_discount_cents")), discountPct: row.GetString("line_discount_pct"),
			markupCents: Cents(row.GetInt64("line_markup_cents")), markupPct: row.GetString("line_markup_pct"),
		}
		// Credit memos write a discount line as a negative quantity. An item
		// keeps its sign, because its quantity also moves stock.
		if line.unitPrice < 0 && line.itemRecordID == "" {
			line.unitPrice = -line.unitPrice
			line.quantity = "-" + line.quantity
		}
		lines = append(lines, line)
	}

	col, err := app.FindCollectionByNameOrId(CollectionCreditMemos)
	if err != nil {
		return nil, err
	}
	id, err := NextSequence(app, "credit_memos.public_id")
	if err != nil {
		return nil, err
	}
	seq, err := NextSequence(app, "company:"+company.Id+":credit_memo_no")
	if err != nil {
		return nil, err
	}
	memo := core.NewRecord(col)
	memo.Set("public_id", id)
	memo.Set("company", company.Id)
	memo.Set("status", "draft")
	if err := assignSalesCurrency(company, memo, contact, effectiveBillCurrency(company, receipt), ""); err != nil {
		return nil, err
	}
	memo.Set("contact", contact.Id)
	memo.Set("sales_receipt", receipt.Id)
	memo.Set("credit_memo_no", fmt.Sprintf("CM-%06d", seq))
	memo.Set("credit_memo_date", string(date))
	memo.Set("subtotal_cents", receipt.GetInt64("subtotal_cents"))
	memo.Set("tax_cents", receipt.GetInt64("tax_cents"))
	memo.Set("total_cents", receipt.GetInt64("total_cents"))
	memo.Set("memo", "Refund of sales receipt "+receipt.GetString("sales_receipt_no"))
	if err := saveObservedDocument(app, tenant, memo, "credit_memo"); err != nil {
		if isUniqueConstraintError(err) {
			return nil, fmt.Errorf("%w: credit_memo_no %q already exists", ErrDocumentConflict, memo.GetString("credit_memo_no"))
		}
		return nil, err
	}
	if _, err := saveDocLinesInTx(app, company.Id, CollectionCreditMemoLines, "credit_memo", "credit_memo_lines.public_id", memo.Id, lines); err != nil {
		return nil, err
	}
	return memo, postDraftCreditMemoInTx(ctx, app, tenant, memo)
}

func salesReceiptRefundContact(app core.App, company, receipt *core.Record, contactID int64) (*core.Record, error) {
	if saved := receipt.GetString("contact"); saved != "" {
		contact, err := app.FindRecordById(CollectionContacts, saved)
		if err != nil || contact.GetString("company") != company.Id {
			return nil, fmt.Errorf("%w: the customer on this sales receipt is unavailable", ErrInvalidDocument)
		}
		return contact, nil
	}
	if contactID == 0 {
		return nil, fmt.Errorf("%w: choose the customer to refund. This cash sale doesn't name one", ErrInvalidDocument)
	}
	contact, err := findCompanyContactByPublicID(app, company.Id, contactID)
	if err != nil {
		return nil, err
	}
	if !contact.GetBool("is_customer") {
		return nil, fmt.Errorf("%w: select a customer", ErrInvalidDocument)
	}
	return contact, nil
}

// salesReceiptCreditMemo is the live credit memo that refunded this receipt.
func salesReceiptCreditMemo(app core.App, company, receiptID string) (*core.Record, error) {
	memo, err := app.FindFirstRecordByFilter(CollectionCreditMemos,
		"company = {:company} && sales_receipt = {:receipt} && status != 'voided' && deleted_at = ''",
		dbx.Params{"company": company, "receipt": receiptID})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return memo, err
}

func ensureSalesReceiptNotRefunded(app core.App, company string, receipt *core.Record) error {
	memo, err := salesReceiptCreditMemo(app, company, receipt.Id)
	if err != nil || memo == nil {
		return err
	}
	return fmt.Errorf("%w: sales receipt %s was refunded with credit memo %s. Void that refund and credit memo first",
		ErrDocumentConflict, receipt.GetString("sales_receipt_no"), memo.GetString("credit_memo_no"))
}

func readSalesReceiptRefund(app core.App, receipt *core.Record) (*SalesReceiptRefund, error) {
	company := receipt.GetString("company")
	memo, err := salesReceiptCreditMemo(app, company, receipt.Id)
	if err != nil || memo == nil {
		return nil, err
	}
	refunds, err := RefundsForCreditMemo(app, company, memo.Id)
	if err != nil {
		return nil, err
	}
	return &SalesReceiptRefund{
		CreditMemoID: memo.GetInt64("public_id"), CreditMemoNo: strings.TrimSpace(memo.GetString("credit_memo_no")),
		CreditMemoDate: memo.GetString("credit_memo_date"), Refunds: refunds,
	}, nil
}
