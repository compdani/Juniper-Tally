package bankstatement

import (
	"fmt"
	"strings"
	"testing"
)

func parseCSVText(t *testing.T, lines ...string) ParsedStatement {
	t.Helper()
	stmt, err := NewDefaultManager().Parse(strings.NewReader(strings.Join(lines, "\n")), FormatCSV, ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return stmt
}

func assertAmounts(t *testing.T, stmt ParsedStatement, want ...int64) {
	t.Helper()
	got := make([]int64, 0, len(stmt.Transactions))
	for _, txn := range stmt.Transactions {
		got = append(got, txn.AmountCents)
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("amounts = %v, want %v", got, want)
	}
}

func TestParseAmountMarkersTouchingDigits(t *testing.T) {
	for raw, want := range map[string]int64{"45.00DR": -4500, "45.00CR": 4500, "DR45.00": -4500, "$45.00dr": -4500, "45.00-": -4500} {
		if got, ok, err := ParseAmount(raw, "."); err != nil || !ok || got != want {
			t.Errorf("ParseAmount(%q) = %d, %v, %v, want %d", raw, got, ok, err, want)
		}
	}
}

func TestDateStyles(t *testing.T) {
	for _, tc := range []struct {
		raw, want string
		ambiguous bool
	}{
		{"1/5/2026", "2026-01-05", true},
		{"1/25/26", "2026-01-25", false},
		{"25/1/2026", "2026-01-25", false},
		{"5.1.2026", "2026-01-05", true},
		{"3/3/2026", "2026-03-03", false},
		{"5-Jan-26", "2026-01-05", false},
		{"Jan 5 2026", "2026-01-05", false},
		{"Sept. 5, 2026", "2026-09-05", false},
		{"January 5, 2026", "2026-01-05", false},
		{"Monday, January 5, 2026", "2026-01-05", false},
		{"01/25/2026 14:03:11", "2026-01-25", false},
		{"01/25/2026 2:03 PM", "2026-01-25", false},
		{"2026-01-05T09:00:00Z", "2026-01-05", false},
	} {
		guess := GuessDateFormat([]string{tc.raw})
		got, ok := ParseDate(tc.raw, guess.Format)
		if !ok || got != tc.want || guess.Ambiguous != tc.ambiguous {
			t.Errorf("%q = %q, %v with %+v, want %q ambiguous=%v", tc.raw, got, ok, guess, tc.want, tc.ambiguous)
		}
	}
}

func TestDateOrderUsesEveryRow(t *testing.T) {
	lines := []string{"Date,Description,Amount"}
	for day := 1; day <= 12; day++ {
		for range 3 {
			lines = append(lines, fmt.Sprintf("%d/2/2026,Row,1.00", day))
		}
	}
	if stmt := parseCSVText(t, lines...); !stmt.Meta.DateFormatAmbiguous {
		t.Fatal("dates that read both ways aren't flagged")
	}
	stmt := parseCSVText(t, append(lines, "13/2/2026,Row,1.00")...)
	if stmt.Meta.DateFormatAmbiguous || stmt.BeginDate != "2026-02-01" || stmt.EndDate != "2026-02-13" {
		t.Fatalf("period = %s to %s, %+v", stmt.BeginDate, stmt.EndDate, stmt.Meta)
	}
}

func TestDebitCreditColumns(t *testing.T) {
	// A lone debit column is money out.
	assertAmounts(t, parseCSVText(t, "Date,Description,Withdrawal", "2026-01-05,Rent,45.00"), -4500)
	// Withdrawals written as negative numbers are still money out.
	assertAmounts(t, parseCSVText(t, "Date,Description,Debit,Credit",
		"2026-01-05,Rent,-45.00,", "2026-01-06,Sale,,10.00", "2026-01-07,Fuel,-5.00,"), -4500, 1000, -500)
	// Among positive ones a negative number is a reversal.
	assertAmounts(t, parseCSVText(t, "Date,Description,Debit,Credit",
		"2026-01-05,Rent,45.00,", "2026-01-06,Fuel,5.00,", "2026-01-07,Rent returned,-45.00,"), -4500, -500, 4500)
	// One column for both sides is a signed amount.
	assertAmounts(t, parseCSVText(t, "Date,Description,Debit/Credit", "2026-01-05,Rent,-45.00", "2026-01-06,Sale,10.00"), -4500, 1000)
	// A text column named like an amount is not one.
	assertAmounts(t, parseCSVText(t, "Date,Payment Type,Description,Amount", "2026-01-05,Card,Rent,-45.00"), -4500)
}

func TestNewestFirstWithinOneDay(t *testing.T) {
	stmt := parseCSVText(t, "Date,Description,Amount,Balance",
		"2026-03-03,Refund,-25.00,935.00",
		"2026-03-03,Fuel,40.00,910.00",
		"2026-03-03,Groceries,50.00,950.00")
	if !stmt.Meta.FlipSign || stmt.EndBalanceCents == nil || *stmt.EndBalanceCents != 93500 {
		t.Fatalf("flip=%v closing=%v", stmt.Meta.FlipSign, stmt.EndBalanceCents)
	}
	assertAmounts(t, stmt, 2500, -4000, -5000)

	// One date out of order doesn't change the direction of the file.
	stmt = parseCSVText(t, "Date,Description,Amount,Balance",
		"2026-03-04,Refund,-25.00,935.00",
		"2026-03-02,Fuel,40.00,910.00",
		"2026-03-03,Groceries,50.00,950.00")
	if !stmt.Meta.FlipSign {
		t.Fatal("sign not detected with one date out of order")
	}
}

func TestDebitCreditMarkerColumn(t *testing.T) {
	for _, tc := range []struct {
		header, out, in string
		want            []int64
	}{
		{"Type", "45.00,DR", "100.00,CR", []int64{-4500, 10000}},
		{"Debit/Credit", "45.00,D", "100.00,C", []int64{-4500, 10000}},
		{"Credit Debit Indicator", "45.00,Debit", "100.00,Credit", []int64{-4500, 10000}},
		{"Transaction Type", "45.00,DEBIT", "100.00,CREDIT", []int64{-4500, 10000}},
		// Signed amounts keep their own sign.
		{"Type", "-45.00,DR", "-5.00,CR", []int64{-4500, -500}},
		// Not a marker.
		{"Type", "45.00,Debit card", "100.00,Transfer", []int64{4500, 10000}},
	} {
		assertAmounts(t, parseCSVText(t, "Date,Description,Amount,"+tc.header, "2026-01-25,Shop,"+tc.out, "2026-01-26,Pay,"+tc.in), tc.want...)
	}
	// A row without a marker is reported, not guessed.
	mapping := ColumnMapping{DateColumn: "Date", AmountColumn: "Amount", MarkerColumn: "Type"}
	stmt, err := NewDefaultManager().Parse(strings.NewReader("Date,Amount,Type\n2026-01-25,45.00,DR\n2026-01-26,7.00,\n"), FormatCSV, ParseOptions{Mapping: &mapping})
	if err != nil {
		t.Fatal(err)
	}
	assertAmounts(t, stmt, -4500)
	if len(stmt.Meta.Diagnostics) != 1 || stmt.Meta.Diagnostics[0].Code != "invalid_marker" {
		t.Fatalf("diagnostics = %+v", stmt.Meta.Diagnostics)
	}
}
