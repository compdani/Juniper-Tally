package reporting

import (
	"fmt"
	"io"
	"strings"

	"codeberg.org/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

// Printable mirrors Laravel's PDF allowlist. Availability and permissions
// must also be checked by the report engine.
func Printable(key string) bool {
	switch key {
	case "reports.income-statement", "reports.balance-sheet", "reports.cash-flow",
		"reports.trial-balance", "reports.ar-aging", "reports.ap-aging",
		"reports.transactions", "reports.account-list", "reports.cash-on-hand",
		"reports.customer-contact-list", "reports.vendor-contact-list", "reports.membership-roster":
		return true
	default:
		return false
	}
}

func Label(key string) string {
	for _, category := range catalog {
		for _, report := range category.Reports {
			if report.Key == key {
				return report.Label
			}
		}
	}
	return key
}

func PrintPDF(out io.Writer, company string, report Result) error {
	pdf := fpdf.New("L", "mm", "Letter", "")
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	pdf.SetMargins(10, 10, 10)
	pdf.SetAutoPageBreak(false, 0)
	pageWidth, pageHeight := pdf.GetPageSize()
	width := pageWidth - 20
	pdf.SetTitle(Label(report.Key), true)
	pdf.SetHeaderFunc(func() {
		pdf.SetFont("Go", "B", 14)
		pdf.CellFormat(width, 8, company+"  |  "+Label(report.Key), "", 1, "", false, 0, "")
		pdf.SetFont("Go", "", 9)
		pdf.CellFormat(width, 6, strings.TrimSpace(printPeriod(report)+"  "+report.Currency), "", 1, "", false, 0, "")
		pdf.Ln(3)
	})
	pdf.AddPage()
	for _, table := range report.Tables {
		if len(table.Columns) == 0 {
			continue
		}
		columnWidth := width / float64(len(table.Columns))
		const lineHeight = 4.5
		draw := func(lines [][]string, start, count int, header bool) {
			for line := start; line < start+count; line++ {
				for i, column := range lines {
					var value string
					if line < len(column) {
						value = column[line]
					}
					align := "L"
					if !header && table.Columns[i].Type == Cents {
						align = "R"
					}
					pdf.CellFormat(columnWidth, lineHeight, value, "", 0, align, header, 0, "")
				}
				pdf.Ln(lineHeight)
			}
		}
		wrap := func(values []any) ([][]string, int) {
			lines := make([][]string, len(table.Columns))
			height := 1
			for i, value := range values {
				if value != nil {
					lines[i] = pdf.SplitText(fmt.Sprint(value), columnWidth)
					height = max(height, len(lines[i]))
				}
			}
			return lines, height
		}
		var headerLines [][]string
		var headerHeight int
		drawHeader := func() {
			pdf.SetFont("Go", "B", 9)
			pdf.SetFillColor(232, 237, 244)
			if table.Label != "" {
				pdf.CellFormat(width, 6, table.Label, "", 1, "", false, 0, "")
			}
			draw(headerLines, 0, headerHeight, true)
			pdf.SetFont("Go", "", 9)
		}
		first := true
		err := exportTable(table, func(values []any) error {
			if first {
				first = false
				pdf.SetFont("Go", "B", 9)
				headerLines, headerHeight = wrap(values)
				if pdf.GetY()+6+float64(headerHeight+1)*lineHeight > pageHeight-10 {
					pdf.AddPage()
				}
				drawHeader()
				return nil
			}
			if len(values) > len(table.Columns) {
				values = []any{fmt.Sprint(values)}
			}
			lines, height := wrap(values)
			for start := 0; start < height; {
				fit := int((pageHeight - 10 - pdf.GetY()) / lineHeight)
				if fit == 0 || (start == 0 && height > fit && height <= int((pageHeight-42)/lineHeight)-headerHeight) {
					pdf.AddPage()
					drawHeader()
					fit = int((pageHeight - 10 - pdf.GetY()) / lineHeight)
				}
				count := min(height-start, fit)
				draw(lines, start, count, false)
				start += count
			}
			return nil
		})
		if err != nil {
			return err
		}
		pdf.Ln(5)
	}
	return pdf.Output(out)
}

func printPeriod(report Result) string {
	p := report.Parameters
	switch {
	case p.AsOf != "":
		return p.AsOf
	case p.Start != "":
		return p.Start + " to " + p.End
	default:
		return ""
	}
}
