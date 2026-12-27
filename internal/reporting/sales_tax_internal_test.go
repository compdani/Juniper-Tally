package reporting

import (
	"testing"

	"github.com/compdani/lineledger/internal/ledger"
)

func TestSalesTaxBucketOfVoidedManualJournal(t *testing.T) {
	for _, tc := range []struct {
		effect   ledger.Cents
		reversed bool
		bucket   string
		amount   ledger.Cents
	}{
		{500, false, "collected", 500},
		{-500, true, "collected", -500},
		{-300, false, "paid", 300},
		{300, true, "paid", -300},
	} {
		bucket, amount := salesTaxBucket(taxReportLine{Effect: tc.effect, Reversed: tc.reversed})
		if bucket != tc.bucket || amount != tc.amount {
			t.Errorf("effect %d reversed %v = %s %d, want %s %d", tc.effect, tc.reversed, bucket, amount, tc.bucket, tc.amount)
		}
	}
}
