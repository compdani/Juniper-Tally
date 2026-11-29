package reporting

import (
	"fmt"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"github.com/compdani/lineledger/internal/ledger"
)

// EmployeePayStubDocument builds the pay statement PDF through the one
// document renderer. The staff preview and the employee portal both call this
// function with the same ledger projection, so the numbers cannot drift.
func EmployeePayStubDocument(app core.App, company *core.Record, stub ledger.EmployeePayStub) (DocumentPDF, string) {
	doc := NewDocumentPDF(company, "Pay Statement", stub.PayRunNo)
	doc.LoadLogo(app, company)
	doc.Date = DocumentDate(stub.PayDate)
	doc.RecipientLabel = "Employee"
	doc.Recipient = stub.EmployeeName
	doc.AddDetail("Employee #", stub.EmployeeNo)
	doc.AddDetail("Job title", stub.JobTitle)
	doc.AddDetail("Pay period", DocumentDate(stub.PeriodStart)+" – "+DocumentDate(stub.PeriodEnd))
	doc.AddDetail("Hours", DocumentQuantity(stub.Hours))
	if stub.HourlyRateCents > 0 {
		doc.AddDetail("Rate", money(stub.HourlyRateCents)+" / hr")
	}

	doc.Columns = []DocumentColumn{
		{Label: "Description", Weight: 5},
		{Label: "Current", Weight: 2, Numeric: true},
		{Label: "Year to date", Weight: 2, Numeric: true},
	}
	add := func(label string, current, ytd int64) {
		doc.Rows = append(doc.Rows, []string{label, money(current), money(ytd)})
	}
	lines := func(title string, rows []ledger.EmployeePayStubLine) {
		if len(rows) == 0 {
			return
		}
		doc.Rows = append(doc.Rows, []string{title, "", ""})
		for _, row := range rows {
			name := row.Name
			if row.TaxableBenefit {
				name += " (taxable benefit)"
			}
			current, ytd := money(row.CurrentCents), money(row.YTDCents)
			if row.CurrentCents == 0 && row.CurrentHundredths != 0 {
				current = payStubHours(row.CurrentHundredths)
			}
			if row.YTDCents == 0 && row.YTDHundredths != 0 {
				ytd = payStubHours(row.YTDHundredths)
			}
			doc.Rows = append(doc.Rows, []string{name, current, ytd})
		}
	}
	lines("Earnings", stub.Lines.Earnings)
	add("Gross earnings", stub.GrossCents, stub.YTDGrossCents)
	lines("Deductions", stub.Lines.Deductions)
	add("Total deductions", stub.EmployeeDeductionsCents, stub.YTDDeductionsCents)
	add("Net pay", stub.NetPayCents, stub.YTDNetCents)
	lines("Employer-paid benefits and accruals", stub.Lines.Benefits)
	if stub.VacationAccruedCents != 0 {
		doc.Rows = append(doc.Rows, []string{"Vacation accrued", money(stub.VacationAccruedCents), ""})
	}
	for _, row := range stub.Lines.Accruals {
		current, ytd := money(row.CurrentCents), money(row.YTDCents)
		if row.CurrentCents == 0 {
			current = payStubHours(row.CurrentHundredths)
		}
		if row.YTDCents == 0 {
			ytd = payStubHours(row.YTDHundredths)
		}
		doc.Rows = append(doc.Rows, []string{row.Name, current, ytd})
	}

	doc.AddTotal("Net pay", stub.NetPayCents)
	doc.Notes = []string{
		"Gross earnings, deductions and net pay are shown for this statement and for the calendar year to date.",
		"Employer-paid amounts are not deducted from your pay.",
	}
	if stub.Status != "posted" && stub.Status != "paid" {
		doc.Notes = append(doc.Notes, "PREVIEW — this pay run has not been posted; figures may change.")
	}
	filename := "pay-statement-" + documentFilenameCharacters(stub.PayRunNo) + "-" + fmt.Sprint(stub.ID)
	return doc, filename
}

func payStubHours(hundredths int64) string {
	return fmt.Sprintf("%.2f hrs", float64(hundredths)/100)
}

func money(cents int64) string {
	return "$" + DocumentMoney(cents)
}

// documentFilenameCharacters mirrors Laravel's
// preg_replace('/[^A-Za-z0-9_-]/', ”, ...) filename scrub.
func documentFilenameCharacters(value string) string {
	var out strings.Builder
	for _, char := range value {
		if char >= 'A' && char <= 'Z' || char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '_' || char == '-' {
			out.WriteRune(char)
		}
	}
	return out.String()
}
