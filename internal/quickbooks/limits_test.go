package quickbooks

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestIIFLineByteCap(t *testing.T) {
	long := "!TRNS\tTRNSID\tMEMO\nTRNS\t1\t" + strings.Repeat("x", MaxIIFLineBytes+10) + "\nENDTRNS\n"
	reader, err := NewIIFReader(strings.NewReader(long))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Next(); !errors.Is(err, ErrIIFLineTooLong) {
		t.Fatalf("err = %v, want ErrIIFLineTooLong", err)
	}
	// A long line just under the cap still reads.
	ok := "!TRNS\tTRNSID\tACCNT\tAMOUNT\tMEMO\nTRNS\t1\tCash\t1.00\t" + strings.Repeat("y", 200_000) + "\nENDTRNS\n"
	reader, _ = NewIIFReader(strings.NewReader(ok))
	txn, err := reader.Next()
	if err != nil || len(txn.Lines) != 1 || len(txn.Lines[0].Memo) != 200_000 {
		t.Fatalf("long memo: %v %+v", err, len(txn.Lines))
	}
}

func TestIIFTransactionLineCap(t *testing.T) {
	var b strings.Builder
	b.WriteString("!TRNS\tTRNSID\tACCNT\tAMOUNT\n!SPL\tACCNT\tAMOUNT\nTRNS\t1\tCash\t1.00\n")
	for i := 0; i < MaxTransactionLines; i++ {
		b.WriteString("SPL\tExpense\t-0.01\n")
	}
	b.WriteString("ENDTRNS\n")
	reader, _ := NewIIFReader(strings.NewReader(b.String()))
	if _, err := reader.Next(); !errors.Is(err, ErrTooManyTransactionLines) {
		t.Fatalf("err = %v, want ErrTooManyTransactionLines", err)
	}
}

func TestJournalCSVTransactionLineCap(t *testing.T) {
	var b strings.Builder
	b.WriteString("Trans #,Type,Date,Num,Name,Memo,Account,Debit,Credit\n1,General Journal,01/01/2026,,,,Cash,1.00,\n")
	for i := 0; i < MaxTransactionLines; i++ {
		b.WriteString(",,,,,,Expense,,0.01\n")
	}
	reader, err := NewJournalCSVReader(strings.NewReader(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Next(); !errors.Is(err, ErrTooManyTransactionLines) {
		t.Fatalf("err = %v, want ErrTooManyTransactionLines", err)
	}
}

func TestCSVRowCaps(t *testing.T) {
	rows := func(header, row string) io.Reader {
		var b strings.Builder
		b.WriteString(header + "\n")
		for i := 0; i <= MaxCSVRows; i++ {
			b.WriteString(row + "\n")
		}
		return strings.NewReader(b.String())
	}
	if _, err := ParseTrialBalance(rows("account_code,debit,credit", "1000,1.00,")); !errors.Is(err, ErrTooManyRows) {
		t.Fatalf("trial balance err = %v", err)
	}
	if _, err := ParseChart(rows("code,name,subtype", "1000,Cash,bank")); !errors.Is(err, ErrTooManyRows) {
		t.Fatalf("chart err = %v", err)
	}
	if _, err := ParseOpenBills(rows("vendor_display_name,bill_no,balance_remaining", "V,1,1.00")); !errors.Is(err, ErrTooManyRows) {
		t.Fatalf("open bills err = %v", err)
	}
}
