package insights

import "testing"

// TestToHomeCentsRoundsHalfAwayFromZero proves the half-cent boundary rounds
// away from zero in both directions instead of truncating.
func TestToHomeCentsRoundsHalfAwayFromZero(t *testing.T) {
	company := testCompany(t, testApp(t), "rounding-co", nil)
	cases := []struct {
		cents int64
		rate  string
		want  int64
	}{
		{1, "1.5", 2},    // 1.5 -> 2
		{-1, "1.5", -2},  // -1.5 -> -2
		{3, "1.1", 3},    // 3.3 -> 3
		{7, "1.25", 9},   // 8.75 -> 9
		{-7, "1.25", -9}, // -8.75 -> -9
		{10, "1.04", 10}, // 10.4 -> 10
	}
	for _, tc := range cases {
		if got := toHomeCents(company, tc.cents, "EUR", tc.rate); got != tc.want {
			t.Fatalf("toHomeCents(%d @ %s) = %d, want %d", tc.cents, tc.rate, got, tc.want)
		}
	}
}
