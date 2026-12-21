package reporting

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// TestPrintPDFSurvivesOversizedHeadingsAndRows proves a table whose heading
// wraps past a whole page, and whose cells wrap past a page, still renders
// instead of looping forever or slicing with a negative count.
func TestPrintPDFSurvivesOversizedHeadingsAndRows(t *testing.T) {
	long := strings.Repeat("Extraordinarily long column heading words ", 120)
	columns := make([]Column, 12)
	values := map[string]any{}
	for i := range columns {
		key := string(rune('a' + i))
		columns[i] = Column{key, long, Text}
		values[key] = strings.Repeat("wrapped cell text ", 400)
	}
	report := Result{Key: "reports.account-list", Tables: []Table{{Key: "lines", Columns: columns, Rows: []Row{{Values: values}}}}}
	done := make(chan error, 1)
	var out bytes.Buffer
	go func() { done <- PrintPDFAt(&out, "Overflow Co", report, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("PrintPDF: %v", err)
		}
		if out.Len() == 0 {
			t.Fatal("empty PDF")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("PrintPDF did not finish: the oversized table looped")
	}
}
