package ledger_test

import (
	"context"
	"errors"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"github.com/compdani/lineledger/internal/ledger"
)

// TestV1PostRevalidatesControlAccountContacts proves posting a REST draft
// re-checks that an AR line's contact is still a live customer.
func TestV1PostRevalidatesControlAccountContacts(t *testing.T) {
	env := newAccountEnv(t)
	ctx := context.Background()
	svc := ledger.NewService(env.app, env.access)
	env.insertAccount(t, env.company, 9101, "1100", "Accounts Receivable", "asset", "accounts_receivable", "debit", true)
	env.insertAccount(t, env.company, 9102, "4000", "Sales", "income", "income", "credit", false)
	customer, err := svc.SaveContact(ctx, env.actor, env.company.Id, ledger.ContactInput{DisplayName: "Customer", IsCustomer: true, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	draft, err := svc.V1CreateJournalEntry(ctx, env.actor, env.company.Id, ledger.V1JournalSaveInput{
		EntryDate: "2026-05-01", Memo: "AR draft",
		Lines: []ledger.V1JournalLineInput{
			{AccountID: 9101, DebitCents: 1000, ContactID: customer.ID},
			{AccountID: 9102, CreditCents: 1000},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	contact := env.accountContact(t, customer.ID)
	contact.Set("is_customer", false)
	if err := env.app.Save(contact); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.V1PostJournalEntry(ctx, env.actor, env.company.Id, ledger.V1JournalActionInput{EntryID: draft.EntryID}); !errors.Is(err, ledger.ErrInvalidCommand) {
		t.Fatalf("post with a non-customer AR contact err = %v, want ErrInvalidCommand", err)
	}
}

// TestProfitAndLossClassifiesCOGSSubtypeAlias proves an expense account with
// the "cogs" subtype lands in cost of goods sold.
func TestProfitAndLossClassifiesCOGSSubtypeAlias(t *testing.T) {
	env := newAccountEnv(t)
	ctx := context.Background()
	svc := ledger.NewService(env.app, env.access)
	env.insertAccount(t, env.company, 9201, "1000", "Bank", "asset", "bank", "debit", false)
	legacy := env.insertAccount(t, env.company, 9202, "5000", "Cost of Sales", "expense", "expense", "debit", false)
	env.insertAccount(t, env.company, 9203, "5010", "Freight In", "expense", "cost_of_goods_sold", "debit", false)
	for _, account := range []int64{9202, 9203} {
		if _, err := svc.V1CreateJournalEntry(ctx, env.actor, env.company.Id, ledger.V1JournalSaveInput{
			Post: true, EntryDate: "2026-05-01", Memo: "COGS",
			Lines: []ledger.V1JournalLineInput{{AccountID: account, DebitCents: 700}, {AccountID: 9201, CreditCents: 700}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Imported books can carry the legacy "cogs" subtype alias; the select
	// field no longer offers it, so set it below the record validator.
	if _, err := env.app.DB().NewQuery(`UPDATE accounts SET subtype = 'cogs' WHERE id = {:id}`).
		Bind(dbx.Params{"id": legacy.Id}).Execute(); err != nil {
		t.Fatal(err)
	}
	report, err := svc.ProfitAndLoss(ctx, env.actor, env.company.Id, "2026-01-01", "2026-12-31")
	if err != nil {
		t.Fatal(err)
	}
	if len(report.CostOfGoodsSold) != 2 || report.TotalCOGSCents != 1400 || len(report.Expenses) != 0 ||
		report.GrossProfitCents != -1400 || report.NetIncomeCents != -1400 {
		t.Fatalf("P&L = %+v", report)
	}
}

// TestAgingPayableExcludesEmployeeReimbursements proves AP aging lists only
// vendor bills.
func TestAgingPayableExcludesEmployeeReimbursements(t *testing.T) {
	ctx := context.Background()
	f := newBillFXTestFixture(t, false)
	post := func(contact int64, billType, no string, cents ledger.Cents) {
		t.Helper()
		draft, err := f.svc.SaveBill(ctx, f.env.actor, f.company.Id, ledger.BillInput{
			ContactID: contact, BillType: billType, BillNo: no, BillDate: "2026-05-01", DueDate: "2026-05-31",
			Lines: []ledger.DocumentLineInput{{AccountID: 7106, Description: no, Quantity: "1", UnitPriceCents: cents}},
		})
		if err != nil {
			t.Fatalf("SaveBill(%s): %v", no, err)
		}
		if _, err := f.svc.PostBill(ctx, f.env.actor, f.company.Id, draft.ID); err != nil {
			t.Fatalf("PostBill(%s): %v", no, err)
		}
	}
	post(int64(f.vendorCAD.GetFloat("public_id")), "vendor", "VEND-1", 10000)
	post(int64(f.employee.GetFloat("public_id")), "employee_reimbursement", "REIMB-1", 2500)
	report, err := f.svc.AgingReport(ctx, f.env.actor, f.company.Id, "2026-06-30", ledger.AgingPayable)
	if err != nil {
		t.Fatal(err)
	}
	if report.Totals.Total != 10000 || len(report.Rows) != 1 {
		t.Fatalf("AP aging = %+v", report)
	}
}

func (e *accountEnv) accountContact(t *testing.T, publicID int64) *core.Record {
	t.Helper()
	rec, err := e.app.FindFirstRecordByFilter(ledger.CollectionContacts, "company = {:company} && public_id = {:id}",
		dbx.Params{"company": e.company.Id, "id": publicID})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}
