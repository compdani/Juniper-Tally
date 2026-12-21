package ledger_test

import (
	"context"
	"errors"
	"testing"

	"github.com/compdani/lineledger/internal/ledger"
)

// TestPostedForeignBillAndPaymentFreezeCurrencyAndRate proves an edit of a
// posted foreign bill / bill payment keeps the locked fx_rate when omitted and
// refuses any change to the currency or locked rate.
func TestPostedForeignBillAndPaymentFreezeCurrencyAndRate(t *testing.T) {
	ctx := context.Background()
	f := newBillFXTestFixture(t, true)
	vendorUSDID := int64(f.vendorUSD.GetFloat("public_id"))
	posted := f.postUSDBill("FREEZE-1", "2026-03-01", "1.30", 100000)

	billInput := func(currency, rate, memo string) ledger.BillInput {
		return ledger.BillInput{
			ID:           posted.ID,
			ContactID:    vendorUSDID,
			BillType:     "vendor",
			BillNo:       "FREEZE-1",
			BillDate:     "2026-03-01",
			DueDate:      "2026-03-01",
			CurrencyCode: currency,
			FXRate:       rate,
			Memo:         memo,
			Lines: []ledger.DocumentLineInput{{
				AccountID:      7106,
				Description:    "Imported service FREEZE-1",
				Quantity:       "1",
				UnitPriceCents: 100000,
			}},
		}
	}
	edited, err := f.svc.SaveBill(ctx, f.env.actor, f.company.Id, billInput("", "", "memo tweak"))
	if err != nil {
		t.Fatalf("memo edit of posted foreign bill: %v", err)
	}
	if edited.CurrencyCode != "USD" || edited.FXRate != posted.FXRate {
		t.Fatalf("posted bill currency/rate drifted on edit: %+v (was %+v)", edited, posted)
	}
	if _, err := f.svc.SaveBill(ctx, f.env.actor, f.company.Id, billInput("CAD", "", "")); !errors.Is(err, ledger.ErrInvalidDocument) {
		t.Fatalf("currency change on posted bill err = %v, want ErrInvalidDocument", err)
	}
	if _, err := f.svc.SaveBill(ctx, f.env.actor, f.company.Id, billInput("USD", "1.45", "")); !errors.Is(err, ledger.ErrInvalidDocument) {
		t.Fatalf("rate change on posted bill err = %v, want ErrInvalidDocument", err)
	}
	if rec := f.reloadBillByPublicID(posted.ID); rec.GetString("fx_rate") != posted.FXRate || rec.GetString("currency_code") != "USD" {
		t.Fatalf("stored bill currency/rate = %q/%q", rec.GetString("currency_code"), rec.GetString("fx_rate"))
	}

	draft, err := f.svc.SaveBillPayment(ctx, f.env.actor, f.company.Id, ledger.BillPaymentInput{
		ContactID:         vendorUSDID,
		PaymentNo:         "PAY-FREEZE",
		PaymentDate:       "2026-04-01",
		PaidFromAccountID: 7101,
		FXRate:            "1.35",
		AmountCents:       100000,
		Applications:      []ledger.BillPaymentApplicationInput{{BillID: posted.ID, AmountCents: 100000}},
	})
	if err != nil {
		t.Fatalf("SaveBillPayment: %v", err)
	}
	pay, err := f.svc.PostBillPayment(ctx, f.env.actor, f.company.Id, draft.ID)
	if err != nil {
		t.Fatalf("PostBillPayment: %v", err)
	}
	payInput := func(currency, rate, memo string) ledger.BillPaymentInput {
		return ledger.BillPaymentInput{
			ID:                pay.ID,
			ContactID:         vendorUSDID,
			PaymentNo:         "PAY-FREEZE",
			PaymentDate:       "2026-04-01",
			PaidFromAccountID: 7101,
			CurrencyCode:      currency,
			FXRate:            rate,
			AmountCents:       100000,
			Memo:              memo,
			Applications:      []ledger.BillPaymentApplicationInput{{BillID: posted.ID, AmountCents: 100000}},
		}
	}
	editedPay, err := f.svc.SaveBillPayment(ctx, f.env.actor, f.company.Id, payInput("", "", "memo tweak"))
	if err != nil {
		t.Fatalf("memo edit of posted foreign bill payment: %v", err)
	}
	if editedPay.CurrencyCode != "USD" || editedPay.FXRate != "1.35" {
		t.Fatalf("posted payment currency/rate drifted on edit: %+v", editedPay)
	}
	if _, err := f.svc.SaveBillPayment(ctx, f.env.actor, f.company.Id, payInput("", "1.50", "")); !errors.Is(err, ledger.ErrInvalidDocument) {
		t.Fatalf("rate change on posted payment err = %v, want ErrInvalidDocument", err)
	}
	if _, err := f.svc.SaveBillPayment(ctx, f.env.actor, f.company.Id, payInput("CAD", "", "")); !errors.Is(err, ledger.ErrInvalidDocument) {
		t.Fatalf("currency change on posted payment err = %v, want ErrInvalidDocument", err)
	}
}
