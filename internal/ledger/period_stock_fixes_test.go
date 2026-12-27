package ledger_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"github.com/compdani/lineledger/internal/ledger"
)

func documentLine(accountID int64, quantity string, price ledger.Cents) ledger.DocumentLineInput {
	return ledger.DocumentLineInput{AccountID: accountID, Description: "Line", Quantity: quantity, UnitPriceCents: price}
}

// A filed return counts everything on the agency's payable account, so neither
// a journal nor an edited vendor credit may change it.
func TestFiledTaxPeriodRefusesJournalsAndVendorCreditEdits(t *testing.T) {
	f := newNegativeLineFixture(t)
	ctx, actor, company := context.Background(), f.env.actor, f.env.company.Id
	bank := f.env.insertAccount(t, f.env.company, 9941000, "1000", "Checking", "asset", "bank", "debit", false)
	line := documentLine(accountPublicID(f.income), "1", 10000)
	line.TaxCodeID = f.gst.ID
	invoice := must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, ledger.InvoiceInput{
		ContactID: f.customer.ID, InvoiceDate: "2026-05-04", Lines: []ledger.DocumentLineInput{line},
	}))
	must[ledger.InvoiceResult](t)(f.svc.PostInvoice(ctx, actor, company, invoice.ID))
	creditInput := ledger.VendorCreditInput{ContactID: f.vendor.ID, CreditDate: "2026-05-05", Lines: []ledger.VendorCreditLineInput{
		{AccountID: accountPublicID(f.expense), Description: "Return", Quantity: "1", UnitPriceCents: 2000, TaxCodeID: f.gst.ID},
	}}
	credit := must[ledger.VendorCreditResult](t)(f.svc.SaveVendorCredit(ctx, actor, company, creditInput))
	must[ledger.VendorCreditResult](t)(f.svc.PostVendorCredit(ctx, actor, company, credit.ID))

	journal := func(date string) ledger.Command {
		return ledger.Command{Action: ledger.ActionCreateDraft, Date: date, Lines: []ledger.LineInput{
			{AccountID: accountPublicID(f.gstPay), DebitCents: 100}, {AccountID: accountPublicID(f.expense), CreditCents: 100},
		}}
	}
	post := func(command ledger.Command) (ledger.Result, error) {
		draft := must[ledger.Result](t)(f.svc.Execute(ctx, actor, company, command))
		return f.svc.Execute(ctx, actor, company, ledger.Command{Action: ledger.ActionPost, EntryID: draft.EntryID, Revision: draft.Revision})
	}
	before := must[ledger.Result](t)(post(journal("2026-05-10")))

	prepared := must[ledger.TaxReturnResult](t)(f.svc.PrepareTaxReturn(ctx, actor, company, ledger.TaxReturnInput{
		TaxAgencyID: f.gst.TaxAgencyID, PeriodStart: "2026-05-01", PeriodEnd: "2026-05-31",
	}))
	must[ledger.TaxReturnResult](t)(f.svc.FileTaxReturn(ctx, actor, company, prepared.ID, accountPublicID(bank)))

	if _, err := post(journal("2026-05-11")); !errors.Is(err, ledger.ErrTaxPeriodFiled) {
		t.Fatalf("journal in a filed period: %v", err)
	}
	if _, err := f.svc.Execute(ctx, actor, company, ledger.Command{Action: ledger.ActionVoid, EntryID: before.EntryID, Revision: before.Revision, Date: "2026-05-12"}); !errors.Is(err, ledger.ErrTaxPeriodFiled) {
		t.Fatalf("void in a filed period: %v", err)
	}
	if _, err := post(journal("2026-06-02")); err != nil {
		t.Fatalf("journal in an open period: %v", err)
	}
	// Taking the tax off would hide the change from a check of the new lines.
	creditInput.ID, creditInput.Lines[0].TaxCodeID = credit.ID, 0
	if _, err := f.svc.SaveVendorCredit(ctx, actor, company, creditInput); !errors.Is(err, ledger.ErrTaxPeriodFiled) {
		t.Fatalf("vendor credit edit in a filed period: %v", err)
	}
	creditInput.CreditDate = "2026-06-05"
	if _, err := f.svc.SaveVendorCredit(ctx, actor, company, creditInput); !errors.Is(err, ledger.ErrTaxPeriodFiled) {
		t.Fatalf("vendor credit moved out of a filed period: %v", err)
	}
}

// Closing uses only credit that exists today, and gives it back when the credit
// memo behind it shrinks.
func TestClosedBalanceIgnoresTheFutureAndFollowsItsCredit(t *testing.T) {
	f := newNegativeLineFixture(t)
	ctx, actor, company := context.Background(), f.env.actor, f.env.company.Id
	today := time.Now().UTC()
	invoice := func(date time.Time, cents ledger.Cents) int64 {
		saved := must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, ledger.InvoiceInput{
			ContactID: f.customer.ID, InvoiceDate: date.Format(time.DateOnly),
			Lines: []ledger.DocumentLineInput{documentLine(accountPublicID(f.income), "1", cents)},
		}))
		return must[ledger.InvoiceResult](t)(f.svc.PostInvoice(ctx, actor, company, saved.ID)).ID
	}
	current, future := invoice(today.AddDate(0, 0, -10), 5000), invoice(today.AddDate(0, 1, 0), 3000)
	input := ledger.CreditMemoInput{
		ContactID: f.customer.ID, CreditMemoDate: today.AddDate(0, 0, -5).Format(time.DateOnly),
		Lines: []ledger.DocumentLineInput{documentLine(accountPublicID(f.income), "1", 5000)},
	}
	memo := must[ledger.CreditMemoResult](t)(f.svc.SaveCreditMemo(ctx, actor, company, input))
	must[ledger.CreditMemoResult](t)(f.svc.PostCreditMemo(ctx, actor, company, memo.ID))
	must[ledger.ReconciliationResult](t)(f.svc.ReconcileDocuments(ctx, actor, company, ledger.AgingReceivable, 0))
	assertClosed := func(id, want int64) {
		t.Helper()
		var got int64
		if err := f.env.app.DB().NewQuery("SELECT CAST(reconciled_cents AS INTEGER) FROM invoices WHERE public_id = {:id}").
			Bind(dbx.Params{"id": id}).Row(&got); err != nil || got != want {
			t.Fatalf("invoice %d closed = %d, %v, want %d", id, got, err, want)
		}
	}
	assertClosed(current, 5000)
	assertClosed(future, 0)

	input.ID, input.Lines[0].UnitPriceCents = memo.ID, 2000
	must[ledger.CreditMemoResult](t)(f.svc.SaveCreditMemo(ctx, actor, company, input))
	assertClosed(current, 2000)
	assertInventoryIntegrity(t, f.env)
}

// After an edit the value still on the books is spread over the months left.
func TestDepreciationFollowsAnEditedCost(t *testing.T) {
	env := newAccountEnv(t)
	svc := ledger.NewService(env.app, env.access)
	ctx := context.Background()
	env.insertAccount(t, env.company, 9702, "1500", "Equipment", "asset", "fixed_asset", "debit", false)
	env.insertAccount(t, env.company, 9703, "1510", "Accumulated Depreciation", "asset", "fixed_asset", "credit", false)
	env.insertAccount(t, env.company, 9711, "6900", "Depreciation Expense", "expense", "other_expense", "debit", false)
	input := ledger.AssetInput{
		Name: "Press", AssetAccountID: 9702, AccumDepreciationAccountID: 9703, DepreciationExpenseAcctID: 9711,
		AcquiredDate: "2025-01-01", InServiceDate: "2025-01-01", CostCents: 1200, UsefulLifeMonths: 12, AutoDepreciate: true,
	}
	asset := must[ledger.AssetResult](t)(svc.SaveAsset(ctx, env.actor, env.company.Id, input))
	run := func(at time.Time, months, total int64) {
		t.Helper()
		if err := svc.GenerateDepreciationDrafts(ctx, env.actor, env.company.Id, at); err != nil {
			t.Fatal(err)
		}
		var row struct {
			Months int64 `db:"months"`
			Total  int64 `db:"total"`
		}
		if err := env.app.DB().NewQuery("SELECT COUNT(*) AS months, CAST(SUM(amount_cents) AS INTEGER) AS total FROM asset_depreciation_entries").One(&row); err != nil {
			t.Fatal(err)
		}
		if row.Months != months || row.Total != total {
			t.Fatalf("depreciation by %s = %+v, want %d months, %d", at.Format(time.DateOnly), row, months, total)
		}
	}
	run(time.Date(2025, 4, 15, 12, 0, 0, 0, time.UTC), 3, 300)
	input.ID, input.CostCents = asset.ID, 2100
	must[ledger.AssetResult](t)(svc.SaveAsset(ctx, env.actor, env.company.Id, input))
	run(time.Date(2025, 5, 15, 12, 0, 0, 0, time.UTC), 4, 500)
	run(time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC), 12, 2100)
}

func TestFundsReachTheJournal(t *testing.T) {
	f := newNegativeLineFixture(t)
	ctx, actor, company := context.Background(), f.env.actor, f.env.company.Id
	f.env.company.Set("features_funds", true)
	if err := f.env.app.Save(f.env.company); err != nil {
		t.Fatal(err)
	}
	bank := f.env.insertAccount(t, f.env.company, 9941000, "1000", "Checking", "asset", "bank", "debit", false)
	fund := insertDimensionReference(t, f.env.app, company, "funds", "Building", 41)
	line := func(account int64) ledger.DocumentLineInput {
		out := documentLine(account, "1", 1000)
		out.FundID = fund
		return out
	}
	assertFund := func(entry int64, account string) {
		t.Helper()
		for _, posted := range journalLines(t, f.env, journalByPublicID(t, f.env, entry).Id) {
			if posted.GetString("account") == account && posted.GetString("fund") != "" {
				return
			}
		}
		t.Fatalf("entry %d has no fund on account %s", entry, account)
	}
	invoice := must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, ledger.InvoiceInput{
		ContactID: f.customer.ID, InvoiceDate: "2026-09-04", Lines: []ledger.DocumentLineInput{line(accountPublicID(f.income))},
	}))
	assertFund(must[ledger.InvoiceResult](t)(f.svc.PostInvoice(ctx, actor, company, invoice.ID)).JournalEntryID, f.income.Id)
	receipt := must[ledger.SalesReceiptResult](t)(f.svc.SaveSalesReceipt(ctx, actor, company, ledger.SalesReceiptInput{
		ContactID: f.customer.ID, ReceiptDate: "2026-09-04", DepositToAccountID: accountPublicID(bank), Post: true,
		Lines: []ledger.SalesReceiptLineInput{{DocumentLineInput: line(accountPublicID(f.income))}},
	}))
	assertFund(receipt.JournalEntryID, f.income.Id)
	bill := must[ledger.BillResult](t)(f.svc.SaveBill(ctx, actor, company, ledger.BillInput{
		ContactID: f.vendor.ID, BillDate: "2026-09-04", Lines: []ledger.DocumentLineInput{line(accountPublicID(f.expense))},
	}))
	assertFund(must[ledger.BillResult](t)(f.svc.PostBill(ctx, actor, company, bill.ID)).JournalEntryID, f.expense.Id)
}

// Three units for 100.00 are worth exactly 100.00, and the bill can still be
// edited after some of them are sold.
func TestBilledStockKeepsItsCostAndCanBeEdited(t *testing.T) {
	for _, method := range []string{"fifo", "weighted_average"} {
		t.Run(method, func(t *testing.T) {
			f := newNegativeLineFixture(t)
			ctx, actor, company := context.Background(), f.env.actor, f.env.company.Id
			f.env.company.Set("inventory_costing_method", method)
			if err := f.env.app.Save(f.env.company); err != nil {
				t.Fatal(err)
			}
			asset := f.env.insertAccount(t, f.env.company, 9941400, "1400", "Inventory", "asset", "inventory", "debit", true)
			cogs := f.env.insertAccount(t, f.env.company, 9945000, "5000", "COGS", "expense", "cost_of_goods_sold", "debit", true)
			item := mustInventoryItem(t, f.svc, f.env, asset)
			billInput := ledger.BillInput{ContactID: f.vendor.ID, BillDate: "2026-11-01", Lines: []ledger.DocumentLineInput{
				{ItemID: item.ID, AccountID: publicID(t, asset), Quantity: "3", UnitPriceCents: 3334, LineDiscountCents: 2},
				documentLine(publicID(t, f.expense), "1", 500),
			}}
			bill := must[ledger.BillResult](t)(f.svc.SaveBill(ctx, actor, company, billInput))
			must[ledger.BillResult](t)(f.svc.PostBill(ctx, actor, company, bill.ID))
			assertSaleInventory(t, f.svc, f.env, "3", 10000, "2026-11-01")

			sell := func(quantity string) (cost int64) {
				t.Helper()
				sale := must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, ledger.InvoiceInput{
					ContactID: f.customer.ID, InvoiceDate: "2026-11-02",
					Lines: []ledger.DocumentLineInput{{ItemID: item.ID, AccountID: publicID(t, f.income), Quantity: quantity, UnitPriceCents: 9000}},
				}))
				posted := must[ledger.InvoiceResult](t)(f.svc.PostInvoice(ctx, actor, company, sale.ID))
				cost, _ = journalSidesForAccount(journalLines(t, f.env, journalByPublicID(t, f.env, posted.JournalEntryID).Id), cogs.Id)
				return cost
			}
			first := sell("1")

			billInput.ID = bill.ID
			billInput.Lines[1].UnitPriceCents = 700
			edited := must[ledger.BillResult](t)(f.svc.SaveBill(ctx, actor, company, billInput))
			if edited.TotalCents != 10700 {
				t.Fatalf("edited bill = %+v", edited)
			}
			reduced := billInput
			reduced.Lines = append([]ledger.DocumentLineInput(nil), billInput.Lines...)
			reduced.Lines[0].Quantity = "0.5"
			if _, err := f.svc.SaveBill(ctx, actor, company, reduced); err == nil {
				t.Fatal("bill cut below what was already sold")
			}
			if rest := sell("2"); first+rest != 10000 {
				t.Fatalf("cost of all three = %d + %d, want 10000", first, rest)
			}
			assertSaleInventory(t, f.svc, f.env, "0", 0, "2026-11-02")
			assertInventoryIntegrity(t, f.env)
		})
	}
}

// A past aging shows what was open then, not what is open now.
func TestAgingAsOfAPastDate(t *testing.T) {
	f := newNegativeLineFixture(t)
	ctx, actor, company := context.Background(), f.env.actor, f.env.company.Id
	bank := f.env.insertAccount(t, f.env.company, 9941000, "1000", "Checking", "asset", "bank", "debit", false)
	invoice := must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, ledger.InvoiceInput{
		ContactID: f.customer.ID, InvoiceDate: "2026-01-10",
		Lines: []ledger.DocumentLineInput{documentLine(accountPublicID(f.income), "1", 10000)},
	}))
	must[ledger.InvoiceResult](t)(f.svc.PostInvoice(ctx, actor, company, invoice.ID))
	receipt := must[ledger.CustomerReceiptResult](t)(f.svc.SaveCustomerReceipt(ctx, actor, company, ledger.CustomerReceiptInput{
		ContactID: f.customer.ID, ReceiptDate: "2026-03-05", DepositToAccountID: accountPublicID(bank), AmountCents: 10000,
		Applications: []ledger.ReceiptApplicationInput{{InvoiceID: invoice.ID, AmountCents: 10000}},
	}))
	must[ledger.CustomerReceiptResult](t)(f.svc.PostCustomerReceipt(ctx, actor, company, receipt.ID))
	for asOf, want := range map[string]ledger.Cents{"2026-01-09": 0, "2026-02-28": 10000, "2026-03-05": 0} {
		report := must[ledger.AgingReportResult](t)(f.svc.AgingReport(ctx, actor, company, asOf, ledger.AgingReceivable))
		if report.Totals.Total != want {
			t.Errorf("aging as of %s = %d, want %d", asOf, report.Totals.Total, want)
		}
	}
}

func TestDocumentsKeepTheContactCurrency(t *testing.T) {
	f := newBillFXTestFixture(t, true)
	ctx, actor, company := context.Background(), f.env.actor, f.company.Id
	bill := func(currency string) error {
		_, err := f.svc.SaveBill(ctx, actor, company, ledger.BillInput{
			ContactID: publicID(t, f.vendorUSD), BillDate: "2026-03-01", CurrencyCode: currency,
			Lines: []ledger.DocumentLineInput{documentLine(7106, "1", 1000)},
		})
		return err
	}
	mustRefuse(t, bill("CAD"), "trades in USD")
	for _, currency := range []string{"", "USD"} {
		if err := bill(currency); err != nil {
			t.Fatalf("currency %q: %v", currency, err)
		}
	}
	_, err := f.svc.SaveVendorCredit(ctx, actor, company, ledger.VendorCreditInput{
		ContactID: publicID(t, f.vendorUSD), CreditDate: "2026-03-01", CurrencyCode: "CAD",
		Lines: []ledger.VendorCreditLineInput{{AccountID: 7106, Description: "Return", Quantity: "1", UnitPriceCents: 1000}},
	})
	mustRefuse(t, err, "trades in USD")
	customer := f.createContact("US Buyer", false, false, "USD")
	customer.Set("is_customer", true)
	f.env.save(customer, "customer")
	_, err = f.svc.SaveInvoice(ctx, actor, company, ledger.InvoiceInput{
		ContactID: publicID(t, customer), InvoiceDate: "2026-03-01", CurrencyCode: "CAD",
		Lines: []ledger.DocumentLineInput{documentLine(7106, "1", 1000)},
	})
	mustRefuse(t, err, "trades in USD")
}
