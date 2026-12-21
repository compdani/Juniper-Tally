package web

import (
	"encoding/csv"
	"mime"
	"strings"
	"testing"
)

func TestReconciliationCSVNeutralizesFormulas(t *testing.T) {
	detail := BankReconciliationDetail{
		BankReconciliationSummary: BankReconciliationSummary{
			AccountCode: "=1000", AccountName: "Cash", StatementDate: "2026-01-31",
		},
		Deposits: []BankReconciliationLine{{EntryNo: "@SUM(A1)", EntryDate: "2026-01-02", Memo: "=HYPERLINK(\"http://x\")", AmountCents: -500}},
		Payments: []BankReconciliationLine{{EntryNo: "+cmd", EntryDate: "2026-01-03", Memo: "-2+3", AmountCents: 100}},
	}
	data, err := reconciliationCSV(detail)
	if err != nil {
		t.Fatal(err)
	}
	reader := csv.NewReader(strings.NewReader(string(data)))
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		for i, cell := range row {
			// The amount column (index 5) carries computed numbers.
			if i == 5 {
				continue
			}
			if cell != "" && strings.ContainsRune("=+-@", rune(cell[0])) {
				t.Fatalf("formula-leading cell %q in row %v", cell, row)
			}
		}
	}
	if !strings.Contains(string(data), "-5.00") {
		t.Fatalf("negative amount was altered: %s", data)
	}
}

func TestReconciliationFilenameIsHeaderSafe(t *testing.T) {
	detail := BankReconciliationDetail{BankReconciliationSummary: BankReconciliationSummary{
		AccountCode: "10\"00\r\nX-Evil: 1", AccountName: "Cash; filename=evil.exe ../..", StatementDate: "2026-01-31",
	}}
	base := reconciliationBaseFilename(detail)
	for _, r := range base {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r == '_') {
			t.Fatalf("unsafe filename character %q in %q", r, base)
		}
	}
	header := reconciliationDisposition("attachment", base+".csv")
	kind, params, err := mime.ParseMediaType(header)
	if err != nil || kind != "attachment" || params["filename"] != base+".csv" {
		t.Fatalf("Content-Disposition %q = %s %v %v", header, kind, params, err)
	}
}
