package ledger

import "testing"

// Voiding a manual journal takes back the bucket the journal went into. It
// must not raise tax collected and tax paid together.
func TestVoidedManualJournalLeavesTaxBuckets(t *testing.T) {
	for _, tc := range []struct {
		name          string
		debit, credit Cents
		reversal      bool
		bucket        string
		value         Cents
	}{
		{"collected", 0, 500, false, "collected", 500},
		{"collected, voided", 500, 0, true, "collected", -500},
		{"paid", 300, 0, false, "paid", 300},
		{"paid, voided", 0, 300, true, "paid", -300},
	} {
		row := filingLedgerRow{Debit: tc.debit, Credit: tc.credit}
		row.IsReversal = tc.reversal
		if bucket, _, value := row.classify(tc.credit - tc.debit); bucket != tc.bucket || value != tc.value {
			t.Errorf("%s = %s %d, want %s %d", tc.name, bucket, value, tc.bucket, tc.value)
		}
	}
}
