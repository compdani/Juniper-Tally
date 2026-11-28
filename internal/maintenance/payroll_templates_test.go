package maintenance

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

// Mirrors tests/Feature/Payroll/OfficialSlipTemplateTest.php for the shipped
// template years and tests the command's missing-map failure.
func TestPayrollSlipTemplateCommandRendersShippedYears(t *testing.T) {
	if err := exec.Command("python3", "-c", "import pymupdf").Run(); err != nil {
		t.Skip("PyMuPDF unavailable")
	}
	for _, year := range []string{"2024", "2025"} {
		cmd := newPayrollTemplatesCommand()
		var output bytes.Buffer
		cmd.SetOut(&output)
		cmd.SetErr(&output)
		cmd.SetArgs([]string{year, "--template-dir", "../../resources/pdf-templates/slips", "--custom-template-dir", t.TempDir()})
		if err := cmd.Execute(); err != nil || !strings.Contains(output.String(), "68 field impressions verified") {
			t.Fatalf("template year %s: %v\n%s", year, err, output.String())
		}
	}
	cmd := newPayrollTemplatesCommand()
	cmd.SetArgs([]string{"2025", "--template-dir", t.TempDir(), "--custom-template-dir", t.TempDir()})
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetErr(&output)
	if err := cmd.Execute(); err == nil || !strings.Contains(output.String(), "field map must both be installed") {
		t.Fatalf("expected missing PDF failure: %v\n%s", err, output.String())
	}
}
