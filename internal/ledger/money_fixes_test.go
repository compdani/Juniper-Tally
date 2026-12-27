package ledger_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"

	"github.com/compdani/lineledger/internal/ledger"
)

func mustRefuse(t *testing.T, err error, text string) {
	t.Helper()
	if !errors.Is(err, ledger.ErrInvalidDocument) || !strings.Contains(err.Error(), text) {
		t.Fatalf("error = %v, want a refusal containing %q", err, text)
	}
}

func must[T any](t *testing.T) func(T, error) T {
	return func(value T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

// A whole-invoice discount lowers the taxable price. Line subtotals and the
// posted income stay gross, because the discount posts to its own account.
func TestInvoiceDiscountLowersTax(t *testing.T) {
	f := newNegativeLineFixture(t)
	ctx, actor, company := context.Background(), f.env.actor, f.env.company.Id
	pct := "10"
	input := ledger.InvoiceInput{
		ContactID: f.customer.ID, InvoiceDate: "2026-09-04", DocumentDiscountPct: &pct,
		Lines: []ledger.DocumentLineInput{
			{AccountID: accountPublicID(f.income), Description: "Taxed", Quantity: "1", UnitPriceCents: 10000, TaxCodeID: f.gst.ID},
			{AccountID: accountPublicID(f.income), Description: "Exempt", Quantity: "1", UnitPriceCents: 10000},
		},
	}
	invoice := must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, input))
	// 5% of the taxed line's 9,000 after discount.
	if invoice.SubtotalCents != 20000 || invoice.DocumentDiscountCents != 2000 || invoice.TaxCents != 450 || invoice.TotalCents != 18450 {
		t.Fatalf("discounted invoice = %+v", invoice)
	}
	if invoice.Lines[0].LineSubtotalCents != 10000 || invoice.Lines[0].LineTaxCents != 450 || invoice.Lines[0].LineTotalCents != 10450 {
		t.Fatalf("taxed line = %+v", invoice.Lines[0])
	}
	posted := must[ledger.InvoiceResult](t)(f.svc.PostInvoice(ctx, actor, company, invoice.ID))
	lines := journalLines(t, f.env, journalByPublicID(t, f.env, posted.JournalEntryID).Id)
	assertJournalSides(t, lines, f.ar.Id, 18450, 0)
	assertJournalSides(t, lines, f.income.Id, 0, 20000)
	assertJournalSides(t, lines, f.gstPay.Id, 0, 450)

	// A posted invoice from before this rule keeps its tax when it is edited.
	if _, err := f.env.app.DB().NewQuery("UPDATE invoices SET tax_after_discount = FALSE").Execute(); err != nil {
		t.Fatal(err)
	}
	input.ID, input.Memo = invoice.ID, "note"
	edited := must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, input))
	if edited.TaxCents != 500 || edited.TotalCents != 18500 || edited.TaxAfterDiscount {
		t.Fatalf("older invoice = %+v", edited)
	}
}

// Tax that can't be recovered was part of the bill's cost, so a vendor credit
// takes it back out of the expense, not out of the tax payable account.
func TestVendorCreditReturnsUnrecoverableTaxToExpense(t *testing.T) {
	f := newNegativeLineFixture(t)
	ctx, actor, company := context.Background(), f.env.actor, f.env.company.Id
	sales := must[ledger.TaxCodeResult](t)(f.svc.SaveTaxCode(ctx, actor, company, ledger.TaxCodeInput{
		TaxAgencyID: f.gst.TaxAgencyID, Code: "ST", Name: "Sales tax 7%", Rate: "7", IsActive: true,
	}))
	for _, tc := range []struct {
		code                 int64
		wantExpense, wantTax int64
	}{{sales.ID, 10700, 0}, {f.gst.ID, 10000, 500}} {
		credit := must[ledger.VendorCreditResult](t)(f.svc.SaveVendorCredit(ctx, actor, company, ledger.VendorCreditInput{
			ContactID: f.vendor.ID, CreditDate: "2026-09-04",
			Lines: []ledger.VendorCreditLineInput{{AccountID: accountPublicID(f.expense), Description: "Return", Quantity: "1", UnitPriceCents: 10000, TaxCodeID: tc.code}},
		}))
		posted := must[ledger.VendorCreditResult](t)(f.svc.PostVendorCredit(ctx, actor, company, credit.ID))
		lines := journalLines(t, f.env, journalByPublicID(t, f.env, posted.JournalEntryID).Id)
		assertJournalSides(t, lines, f.expense.Id, 0, tc.wantExpense)
		assertJournalSides(t, lines, f.gstPay.Id, 0, tc.wantTax)
		assertJournalSides(t, lines, f.ap.Id, tc.wantExpense+tc.wantTax, 0)
	}
}

func TestDepositedReceiptKeepsItsMoney(t *testing.T) {
	f := newNegativeLineFixture(t)
	ctx, actor, company := context.Background(), f.env.actor, f.env.company.Id
	bank := f.env.insertAccount(t, f.env.company, 9941000, "1000", "Checking", "asset", "bank", "debit", false)
	undeposited := f.env.insertAccount(t, f.env.company, 9941200, "1200", "Undeposited Funds", "asset", "undeposited_funds", "debit", true)
	input := ledger.CustomerReceiptInput{
		ContactID: f.customer.ID, ReceiptDate: "2026-09-04",
		DepositToAccountID: accountPublicID(undeposited), AmountCents: 5000,
	}
	receipt := must[ledger.CustomerReceiptResult](t)(f.svc.SaveCustomerReceipt(ctx, actor, company, input))
	must[ledger.CustomerReceiptResult](t)(f.svc.PostCustomerReceipt(ctx, actor, company, receipt.ID))
	deposit := must[int64](t)(f.svc.V1CreateDeposit(ctx, actor, company, ledger.V1DepositSaveInput{
		Post: true, BankAccountID: accountPublicID(bank), DepositNo: "DEP-7", DepositDate: "2026-09-05",
		Lines: []ledger.V1DepositLineInput{{CustomerReceiptID: receipt.ID}},
	}))

	_, err := f.svc.VoidCustomerReceipt(ctx, actor, company, receipt.ID)
	mustRefuse(t, err, "This payment is on deposit DEP-7")
	input.ID = receipt.ID
	changed := input
	changed.AmountCents = 6000
	_, err = f.svc.SaveCustomerReceipt(ctx, actor, company, changed)
	mustRefuse(t, err, "This payment is on deposit DEP-7")
	changed = input
	changed.DepositToAccountID = accountPublicID(bank)
	_, err = f.svc.SaveCustomerReceipt(ctx, actor, company, changed)
	mustRefuse(t, err, "This payment is on deposit DEP-7")
	input.Memo = "Check 1042"
	if edited := must[ledger.CustomerReceiptResult](t)(f.svc.SaveCustomerReceipt(ctx, actor, company, input)); edited.Memo != "Check 1042" {
		t.Fatalf("memo edit = %+v", edited)
	}
	must[ledger.DepositResult](t)(f.svc.VoidDeposit(ctx, actor, company, deposit))
	must[ledger.CustomerReceiptResult](t)(f.svc.VoidCustomerReceipt(ctx, actor, company, receipt.ID))
}

func TestPaidDocumentsKeepTheirContactAndTotal(t *testing.T) {
	f := newNegativeLineFixture(t)
	ctx, actor, company := context.Background(), f.env.actor, f.env.company.Id
	bank := f.env.insertAccount(t, f.env.company, 9941000, "1000", "Checking", "asset", "bank", "debit", false)
	other := must[ledger.ContactResult](t)(f.svc.SaveContact(ctx, actor, company, ledger.ContactInput{
		DisplayName: "Other", IsCustomer: true, IsVendor: true, Active: true,
	}))

	invoiceInput := ledger.InvoiceInput{ContactID: f.customer.ID, InvoiceDate: "2026-09-04", Lines: []ledger.DocumentLineInput{
		{AccountID: accountPublicID(f.income), Description: "Work", Quantity: "1", UnitPriceCents: 10000}}}
	invoice := must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, invoiceInput))
	must[ledger.InvoiceResult](t)(f.svc.PostInvoice(ctx, actor, company, invoice.ID))
	receipt := must[ledger.CustomerReceiptResult](t)(f.svc.SaveCustomerReceipt(ctx, actor, company, ledger.CustomerReceiptInput{
		ContactID: f.customer.ID, ReceiptDate: "2026-09-05", DepositToAccountID: accountPublicID(bank), AmountCents: 6000,
		Applications: []ledger.ReceiptApplicationInput{{InvoiceID: invoice.ID, AmountCents: 6000}},
	}))
	must[ledger.CustomerReceiptResult](t)(f.svc.PostCustomerReceipt(ctx, actor, company, receipt.ID))
	invoiceInput.ID, invoiceInput.ContactID = invoice.ID, other.ID
	_, err := f.svc.SaveInvoice(ctx, actor, company, invoiceInput)
	mustRefuse(t, err, "Payments are applied to this invoice")
	must[ledger.CustomerReceiptResult](t)(f.svc.VoidCustomerReceipt(ctx, actor, company, receipt.ID))
	must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, invoiceInput))

	billInput := ledger.BillInput{ContactID: f.vendor.ID, BillDate: "2026-09-04", Lines: []ledger.DocumentLineInput{
		{AccountID: accountPublicID(f.expense), Description: "Paper", Quantity: "1", UnitPriceCents: 10000}}}
	bill := must[ledger.BillResult](t)(f.svc.SaveBill(ctx, actor, company, billInput))
	must[ledger.BillResult](t)(f.svc.PostBill(ctx, actor, company, bill.ID))
	payment := must[ledger.BillPaymentResult](t)(f.svc.SaveBillPayment(ctx, actor, company, ledger.BillPaymentInput{
		ContactID: f.vendor.ID, PaymentDate: "2026-09-05", PaidFromAccountID: accountPublicID(bank), AmountCents: 6000,
		Applications: []ledger.BillPaymentApplicationInput{{BillID: bill.ID, AmountCents: 6000}},
	}))
	must[ledger.BillPaymentResult](t)(f.svc.PostBillPayment(ctx, actor, company, payment.ID))
	billInput.ID, billInput.ContactID = bill.ID, other.ID
	_, err = f.svc.SaveBill(ctx, actor, company, billInput)
	mustRefuse(t, err, "Payments are applied to this bill")
	billInput.ContactID = f.vendor.ID
	billInput.Lines[0].UnitPriceCents = 5000
	_, err = f.svc.SaveBill(ctx, actor, company, billInput)
	mustRefuse(t, err, "already applied 60.00")
	billInput.Lines[0].UnitPriceCents = 6000
	if paid := must[ledger.BillResult](t)(f.svc.SaveBill(ctx, actor, company, billInput)); paid.Status != "paid" {
		t.Fatalf("bill reduced to its payments = %+v", paid)
	}
}

// Automatic reconciliation belongs to the old contact's credit, so it goes back
// when the invoice moves or no longer has room for it.
func TestEditedInvoiceGivesBackReconciledCredit(t *testing.T) {
	f := newNegativeLineFixture(t)
	ctx, actor, company := context.Background(), f.env.actor, f.env.company.Id
	other := must[ledger.ContactResult](t)(f.svc.SaveContact(ctx, actor, company, ledger.ContactInput{
		DisplayName: "Other", IsCustomer: true, Active: true,
	}))
	input := ledger.InvoiceInput{ContactID: f.customer.ID, InvoiceDate: "2026-09-04", Lines: []ledger.DocumentLineInput{
		{AccountID: accountPublicID(f.income), Description: "Work", Quantity: "1", UnitPriceCents: 10000}}}
	invoice := must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, input))
	must[ledger.InvoiceResult](t)(f.svc.PostInvoice(ctx, actor, company, invoice.ID))
	if _, err := f.env.app.DB().NewQuery("UPDATE invoices SET reconciled_cents = 8000, status = 'partial'").Execute(); err != nil {
		t.Fatal(err)
	}
	input.ID = invoice.ID
	input.Lines[0].UnitPriceCents = 5000
	if cut := must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, input)); cut.ReconciledCents != 5000 || cut.Status != "paid" {
		t.Fatalf("reduced invoice = %+v", cut)
	}
	input.ContactID = other.ID
	if moved := must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, input)); moved.ReconciledCents != 0 || moved.Status != "posted" {
		t.Fatalf("moved invoice = %+v", moved)
	}
}

// Editing a fulfilment invoice or bill keeps the order quantity used up, and a
// fixed discount is shared out by quantity across partial fulfilments.
func TestOrderFulfilmentKeepsLinksAndSharesDiscount(t *testing.T) {
	f := newNegativeLineFixture(t)
	ctx, actor, company := context.Background(), f.env.actor, f.env.company.Id

	order := must[ledger.SalesOrderResult](t)(f.svc.SaveSalesOrder(ctx, actor, company, ledger.SalesOrderInput{
		ContactID: f.customer.ID, OrderDate: "2026-09-04",
		Lines: []ledger.SalesOrderLineInput{{AccountID: accountPublicID(f.income), Description: "Widget", Quantity: "3", UnitPriceCents: 1000, LineDiscountCents: 100}},
	}))
	var discount ledger.Cents
	var invoice ledger.InvoiceResult
	for range 3 {
		invoice = must[ledger.InvoiceResult](t)(f.svc.FulfillSalesOrder(ctx, actor, company, order.ID, []ledger.SalesOrderFulfillment{{LineID: order.Lines[0].ID, Quantity: "1"}}))
		if got := invoice.Lines[0].LineDiscountCents; got < 33 || got > 34 {
			t.Fatalf("partial discount = %d", got)
		}
		discount += invoice.Lines[0].LineDiscountCents
	}
	if discount != 100 {
		t.Fatalf("invoiced discount = %d, want 100", discount)
	}
	invoiced := func() string {
		var quantity string
		if err := f.env.app.DB().NewQuery("SELECT printf('%.4f', SUM(quantity)) FROM invoice_lines WHERE sales_order_line = {:line}").
			Bind(dbx.Params{"line": order.Lines[0].RecordID}).Row(&quantity); err != nil {
			t.Fatal(err)
		}
		return quantity
	}
	edit := ledger.InvoiceInput{ID: invoice.ID, ContactID: f.customer.ID, InvoiceDate: "2026-09-06", Lines: []ledger.DocumentLineInput{
		{AccountID: accountPublicID(f.income), Description: "Widget", Quantity: "1", UnitPriceCents: 1000},
		{AccountID: accountPublicID(f.income), Description: "Delivery", Quantity: "1", UnitPriceCents: 500},
	}}
	saved := must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, edit)) // no line ids, like the API
	if got := invoiced(); got != "3.0000" {
		t.Fatalf("invoiced after an edit without line ids = %s", got)
	}
	edit.Lines[0].ID, edit.Lines[0].Description = saved.Lines[0].ID, "Blue widget"
	edit.Lines[1].ID = saved.Lines[1].ID
	saved = must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, edit))
	if got := invoiced(); got != "3.0000" {
		t.Fatalf("invoiced after renaming the line = %s", got)
	}
	edit.Lines = edit.Lines[1:]
	edit.Lines[0].ID = saved.Lines[1].ID
	must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, edit))
	if got := invoiced(); got != "2.0000" {
		t.Fatalf("invoiced after removing the line = %s", got)
	}

	purchase := must[ledger.PurchaseOrderResult](t)(f.svc.SavePurchaseOrder(ctx, actor, company, ledger.PurchaseOrderInput{
		ContactID: f.vendor.ID, PODate: "2026-09-04",
		Lines: []ledger.PurchaseOrderLineInput{{AccountID: accountPublicID(f.expense), Description: "Paper", Quantity: "4", UnitPriceCents: 1000, LineDiscountCents: 200}},
	}))
	if purchase.TotalCents != 3800 || purchase.Lines[0].LineSubtotalCents != 3800 {
		t.Fatalf("purchase order = %+v", purchase)
	}
	bill := must[ledger.BillResult](t)(f.svc.FulfillPurchaseOrder(ctx, actor, company, purchase.ID, []ledger.PurchaseOrderFulfillment{{LineID: purchase.Lines[0].ID, Quantity: "1"}}))
	if bill.TotalCents != 950 {
		t.Fatalf("partial bill = %+v", bill)
	}
	must[ledger.BillResult](t)(f.svc.SaveBill(ctx, actor, company, ledger.BillInput{ID: bill.ID, ContactID: f.vendor.ID, BillDate: "2026-09-06", Lines: []ledger.DocumentLineInput{
		{AccountID: accountPublicID(f.expense), Description: "Paper", Quantity: "1", UnitPriceCents: 1000, LineDiscountCents: 50},
	}}))
	if got := must[ledger.PurchaseOrderResult](t)(f.svc.GetPurchaseOrder(ctx, actor, company, purchase.ID)).Lines[0].QtyBilled; got != "1.0000" {
		t.Fatalf("billed after editing the bill = %s", got)
	}
}
