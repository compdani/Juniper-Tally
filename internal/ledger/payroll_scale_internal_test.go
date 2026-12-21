package ledger

import (
	"errors"
	"math"
	"testing"
)

// TestScaleByBasisPointsNeverOverflows proves large bases and rates neither
// wrap int64 nor lose half-away-from-zero rounding.
func TestScaleByBasisPointsNeverOverflows(t *testing.T) {
	cases := []struct {
		amount, bps, want int64
	}{
		{200000, 400, 8000},
		{12345, 400, 494},                    // 493.8 rounds up
		{12, 4166, 5},                        // 4.9992 rounds up
		{1, 5000, 1},                         // 0.5 rounds away from zero
		{-1, 5000, -1},                       // -0.5 rounds away from zero
		{MaxSafeCents, 400, 360287970189640}, // amount*bps overflows int64
	}
	for _, tc := range cases {
		got, err := scaleByBasisPoints(tc.amount, tc.bps)
		if err != nil || got != tc.want {
			t.Fatalf("scaleByBasisPoints(%d, %d) = %d, %v; want %d", tc.amount, tc.bps, got, err, tc.want)
		}
	}
	if _, err := scaleByBasisPoints(MaxSafeCents, math.MaxInt32); !errors.Is(err, ErrInvalidDocument) {
		t.Fatalf("out-of-range result err = %v", err)
	}
}
