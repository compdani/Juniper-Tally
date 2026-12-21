package bankstatement

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestPDFParserEnforcesMaxTransactions(t *testing.T) {
	var b strings.Builder
	b.WriteString("Statement period January 2026\n")
	for i := 1; i <= 6; i++ {
		fmt.Fprintf(&b, "Jan %02d  PURCHASE %d   -1.00   %d.00\n", i, i, 100-i)
	}
	parser := PDFParser{Extractor: fixturePDFExtractor{text: b.String()}}
	_, err := parser.Parse(strings.NewReader("%PDF-1.7\n"), FormatPDF, ParseOptions{Limits: Limits{MaxTransactions: 5}})
	if !errors.Is(err, ErrTooManyTransactions) {
		t.Fatalf("err = %v, want ErrTooManyTransactions", err)
	}
	if _, err := parser.Parse(strings.NewReader("%PDF-1.7\n"), FormatPDF, ParseOptions{Limits: Limits{MaxTransactions: 6}}); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
}

func TestPDFYearlessDatesRollOverDecemberToJanuary(t *testing.T) {
	cases := map[string]string{
		"two years on period line": "Statement period Dec 15, 2025 - Jan 14, 2026\n",
		"closing date only":        "Statement date January 14, 2026\n",
	}
	for name, header := range cases {
		t.Run(name, func(t *testing.T) {
			text := header +
				"Dec 20  COFFEE         -4.50\n" +
				"Dec 31  PAYROLL      2000.00\n" +
				"Jan 02  RENT        -1200.00\n"
			got := structurePDFText(text)
			want := []string{"2025-12-20", "2025-12-31", "2026-01-02"}
			if len(got.transactions) != len(want) {
				t.Fatalf("transactions = %+v", got.transactions)
			}
			for i, txn := range got.transactions {
				if txn.Date != want[i] {
					t.Fatalf("txn[%d].Date = %s, want %s", i, txn.Date, want[i])
				}
			}
			if got.beginDate != "2025-12-20" || got.endDate != "2026-01-02" {
				t.Fatalf("period = %s..%s", got.beginDate, got.endDate)
			}
		})
	}
	// A single-year statement keeps its year.
	got := structurePDFText("Statement period March 2026\nMar 03  FEE  -1.00\nMar 09  DEPOSIT  5.00\n")
	if len(got.transactions) != 2 || got.transactions[0].Date != "2026-03-03" {
		t.Fatalf("single-year statement = %+v", got.transactions)
	}
}

func TestPDFNumericDatesUseOneOrderForWholeDocument(t *testing.T) {
	// 25/01/2026 proves day-first; 02/01/26 must then be 2 January, not 1 February.
	text := "Statement 2026\n" +
		"25/01/2026  SHOP   -1.00\n" +
		"02/01/26    CAFE   -2.00\n"
	got := structurePDFText(text)
	if len(got.transactions) != 2 || got.transactions[0].Date != "2026-01-25" || got.transactions[1].Date != "2026-01-02" {
		t.Fatalf("day-first document = %+v", got.transactions)
	}
	// Without evidence both two- and four-digit years read month-first.
	text = "Statement 2026\n" +
		"02/01/2026  SHOP   -1.00\n" +
		"02/01/26    CAFE   -2.00\n"
	got = structurePDFText(text)
	if len(got.transactions) != 2 || got.transactions[0].Date != "2026-02-01" || got.transactions[1].Date != "2026-02-01" {
		t.Fatalf("month-first document = %+v", got.transactions)
	}
}

func TestPdftotextExtractorRejectsOptionLikePaths(t *testing.T) {
	for _, path := range []string{"", "  ", "-v", "-opw secret"} {
		if _, err := (PdftotextExtractor{}).Extract(context.Background(), path); !errors.Is(err, ErrPDFUnreadable) {
			t.Fatalf("Extract(%q) err = %v, want ErrPDFUnreadable", path, err)
		}
	}
}

func TestParseAmountCurrencyParenthesesAndLetters(t *testing.T) {
	for raw, want := range map[string]int64{
		"$ (45.00)":   -4500,
		"CAD (45.00)": -4500,
		"CA$(45.00)":  -4500,
		"(45.00) USD": -4500,
		"(45.00)":     -4500,
		"USD 12.50":   1250,
		"12.50 CR":    1250,
		"12.50 DR":    -1250,
		"12.50 DEBIT": -1250,
		"cad 3.00":    300,
		"CA$1,234.56": 123456,
		"−7.00":       -700,
		"US$ (1.00)":  -100,
	} {
		got, ok, err := ParseAmount(raw, ".")
		if err != nil || !ok || got != want {
			t.Errorf("ParseAmount(%q) = %d, %v, %v; want %d", raw, got, ok, err, want)
		}
	}
	for _, raw := range []string{"12.50 refund", "abc 4.00", "1e5", "Total 10.00", "4.00 pending"} {
		if _, _, err := ParseAmount(raw, "."); !errors.Is(err, ErrInvalidAmount) {
			t.Errorf("ParseAmount(%q) err = %v, want ErrInvalidAmount", raw, err)
		}
	}
}

func TestPaginateHugeLimitDoesNotOverflow(t *testing.T) {
	statement := ParsedStatement{Transactions: []ParsedTransaction{
		{Date: "2026-01-01", AmountCents: 1}, {Date: "2026-01-02", AmountCents: 2}, {Date: "2026-01-03", AmountCents: 3},
	}}
	page, err := statement.Paginate(PageOptions{Offset: 1, Limit: math.MaxInt})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.HasMore {
		t.Fatalf("page = %+v", page)
	}
}
