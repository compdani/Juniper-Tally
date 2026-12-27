package ledger_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/compdani/lineledger/internal/ledger"
)

// A sale can come to exactly zero. With nothing to enter it posts without a
// journal entry, and it can still be edited or voided.
func TestFreeInvoice(t *testing.T) {
	f := newNegativeLineFixture(t)
	ctx, actor, company := context.Background(), f.env.actor, f.env.company.Id
	line := ledger.DocumentLineInput{AccountID: accountPublicID(f.income), Description: "Sample", Quantity: "1"}
	input := ledger.InvoiceInput{ContactID: f.customer.ID, InvoiceDate: "2026-09-04", Lines: []ledger.DocumentLineInput{line}}

	invoice := must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, input))
	posted := must[ledger.InvoiceResult](t)(f.svc.PostInvoice(ctx, actor, company, invoice.ID))
	if posted.Status != "paid" || posted.TotalCents != 0 || posted.JournalEntryID != 0 {
		t.Fatalf("posted free invoice = %+v", posted)
	}
	// Posting again changes nothing, and voiding needs no entry to reverse.
	must[ledger.InvoiceResult](t)(f.svc.PostInvoice(ctx, actor, company, invoice.ID))
	if voided := must[ledger.InvoiceResult](t)(f.svc.VoidInvoice(ctx, actor, company, invoice.ID)); voided.Status != "voided" {
		t.Fatalf("voided free invoice = %+v", voided)
	}

	// Giving a posted free invoice a price enters it in the ledger.
	invoice = must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, input))
	must[ledger.InvoiceResult](t)(f.svc.PostInvoice(ctx, actor, company, invoice.ID))
	input.ID, input.Lines[0].UnitPriceCents = invoice.ID, 1000
	priced := must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, input))
	if priced.Status != "posted" || priced.TotalCents != 1000 || priced.JournalEntryID == 0 {
		t.Fatalf("priced invoice = %+v", priced)
	}
	assertJournalSides(t, journalLines(t, f.env, journalByPublicID(t, f.env, priced.JournalEntryID).Id), f.ar.Id, 1000, 0)

	// Its entry can't be emptied afterwards, but a full discount still works.
	input.Lines[0].UnitPriceCents = 0
	_, err := f.svc.SaveInvoice(ctx, actor, company, input)
	mustRefuse(t, err, "Void it instead")
	full := "100"
	input.Lines[0].UnitPriceCents, input.DocumentDiscountPct = 1000, &full
	discounted := must[ledger.InvoiceResult](t)(f.svc.SaveInvoice(ctx, actor, company, input))
	if discounted.Status != "paid" || discounted.TotalCents != 0 || discounted.JournalEntryID != priced.JournalEntryID {
		t.Fatalf("fully discounted invoice = %+v", discounted)
	}
	lines := journalLines(t, f.env, journalByPublicID(t, f.env, discounted.JournalEntryID).Id)
	assertJournalSides(t, lines, f.ar.Id, 0, 0)
	assertJournalSides(t, lines, f.income.Id, 0, 1000)
	must[ledger.InvoiceResult](t)(f.svc.VoidInvoice(ctx, actor, company, invoice.ID))

	if report, err := ledger.CheckIntegrity(ctx, f.env.app, company); err != nil || !report.OK {
		t.Fatalf("integrity = %+v, %v", report, err)
	}
}

// Giving stock away still moves its cost out of inventory.
func TestFreeInvoiceWithStock(t *testing.T) {
	env := newAccountEnv(t)
	svc := ledger.NewService(env.app, env.access)
	ctx := context.Background()
	asset := env.insertAccount(t, env.company, 9401400, "1400", "Inventory Asset", "asset", "inventory", "debit", true)
	income := env.insertAccount(t, env.company, 9404000, "4000", "Sales", "income", "income", "credit", false)
	cogs := env.insertAccount(t, env.company, 9405000, "5000", "COGS", "expense", "cost_of_goods_sold", "debit", true)
	receivable := env.insertAccount(t, env.company, 9401200, "1200", "Accounts Receivable", "asset", "accounts_receivable", "debit", true)
	stock := mustInventoryItem(t, svc, env, asset)
	contact := insertTaxContact(t, env, env.company, 9400001, "Sample Taker", true, false)
	seedSaleStock(t, svc, env, stock.ID, publicID(t, cogs))
	before := itemByPublicID(t, env.app, env.company.Id, stock.ID).GetString("qty_on_hand")

	draft := must[ledger.InvoiceResult](t)(svc.SaveInvoice(ctx, env.actor, env.company.Id, ledger.InvoiceInput{
		ContactID: contact.GetInt64("public_id"), InvoiceDate: "2026-11-03",
		Lines: []ledger.DocumentLineInput{{ItemID: stock.ID, AccountID: publicID(t, income), Quantity: "1"}},
	}))
	posted := must[ledger.InvoiceResult](t)(svc.PostInvoice(ctx, env.actor, env.company.Id, draft.ID))
	if posted.Status != "paid" || posted.JournalEntryID == 0 {
		t.Fatalf("free stock invoice = %+v", posted)
	}
	lines := journalLines(t, env, journalByPublicID(t, env, posted.JournalEntryID).Id)
	cost, _ := journalSidesForAccount(lines, cogs.Id)
	if cost <= 0 || len(lines) != 2 {
		t.Fatalf("cost = %d on %d lines, want only the stock cost", cost, len(lines))
	}
	assertJournalSides(t, lines, asset.Id, 0, cost)
	assertJournalSides(t, lines, receivable.Id, 0, 0)
	must[ledger.InvoiceResult](t)(svc.VoidInvoice(ctx, env.actor, env.company.Id, draft.ID))
	if after := itemByPublicID(t, env.app, env.company.Id, stock.ID).GetString("qty_on_hand"); after != before {
		t.Fatalf("quantity after void = %s, want %s", after, before)
	}
	assertInventoryIntegrity(t, env)
}

func TestFreeSalesReceipt(t *testing.T) {
	f := newNegativeLineFixture(t)
	ctx, actor, company := context.Background(), f.env.actor, f.env.company.Id
	bank := f.env.insertAccount(t, f.env.company, 9941000, "1000", "Checking", "asset", "bank", "debit", false)
	input := ledger.SalesReceiptInput{
		ContactID: f.customer.ID, ReceiptDate: "2026-09-04", DepositToAccountID: accountPublicID(bank), Post: true,
		Lines: []ledger.SalesReceiptLineInput{{DocumentLineInput: ledger.DocumentLineInput{
			AccountID: accountPublicID(f.income), Description: "Sample", Quantity: "1",
		}}},
	}
	receipt := must[ledger.SalesReceiptResult](t)(f.svc.SaveSalesReceipt(ctx, actor, company, input))
	if receipt.Status != "posted" || receipt.TotalCents != 0 || receipt.JournalEntryID != 0 {
		t.Fatalf("free receipt = %+v", receipt)
	}
	input.ID, input.Lines[0].UnitPriceCents = receipt.ID, 700
	priced := must[ledger.SalesReceiptResult](t)(f.svc.SaveSalesReceipt(ctx, actor, company, input))
	if priced.JournalEntryID == 0 {
		t.Fatalf("priced receipt = %+v", priced)
	}
	assertJournalSides(t, journalLines(t, f.env, journalByPublicID(t, f.env, priced.JournalEntryID).Id), bank.Id, 700, 0)
	input.Lines[0].UnitPriceCents = 0
	_, err := f.svc.SaveSalesReceipt(ctx, actor, company, input)
	mustRefuse(t, err, "Void it instead")

	input.ID = 0
	free := must[ledger.SalesReceiptResult](t)(f.svc.SaveSalesReceipt(ctx, actor, company, input))
	if voided := must[ledger.SalesReceiptResult](t)(f.svc.VoidSalesReceipt(ctx, actor, company, free.ID)); voided.Status != "voided" {
		t.Fatalf("voided free receipt = %+v", voided)
	}
}

// Stock keeps its value in the inventory account, so an item can't stop being
// tracked or change that account until its quantity is zero.
func TestStockedItemKeepsItsInventoryAccount(t *testing.T) {
	env := newAccountEnv(t)
	svc := ledger.NewService(env.app, env.access)
	ctx := context.Background()
	asset := env.insertAccount(t, env.company, 9951200, "1200", "Inventory", "asset", "inventory", "debit", true)
	other := env.insertAccount(t, env.company, 9951210, "1210", "Second inventory", "asset", "inventory", "debit", false)
	item := mustInventoryItem(t, svc, env, asset)
	edit := ledger.ItemInput{
		ID: item.ID, Name: "Widget", SKU: "W-1", Type: "inventory", TrackInventory: true, Active: true,
		InventoryAssetAccountID: publicID(t, asset),
	}
	setOnHand := func(qty string) {
		t.Helper()
		rec := itemByPublicID(t, env.app, env.company.Id, item.ID)
		rec.Set("qty_on_hand", qty)
		if err := env.app.Save(rec); err != nil {
			t.Fatal(err)
		}
	}
	save := func(change func(*ledger.ItemInput)) error {
		input := edit
		input.ExpectedUpdated = itemByPublicID(t, env.app, env.company.Id, item.ID).GetString("updated")
		change(&input)
		_, err := svc.SaveItem(ctx, env.actor, env.company.Id, input)
		return err
	}
	untrack := func(in *ledger.ItemInput) { in.TrackInventory, in.Type = false, "service" }
	move := func(in *ledger.ItemInput) { in.InventoryAssetAccountID = publicID(t, other) }

	setOnHand("3")
	for _, change := range []func(*ledger.ItemInput){untrack, move} {
		if err := save(change); !errors.Is(err, ledger.ErrInvalidInventory) || !strings.Contains(err.Error(), "stock on hand") {
			t.Fatalf("error = %v, want a stock on hand refusal", err)
		}
	}
	if err := save(func(in *ledger.ItemInput) { in.Name = "Widget, large" }); err != nil {
		t.Fatalf("rename a stocked item: %v", err)
	}
	setOnHand("0")
	for _, change := range []func(*ledger.ItemInput){move, untrack} {
		if err := save(change); err != nil {
			t.Fatalf("change an item with no stock: %v", err)
		}
	}
}
