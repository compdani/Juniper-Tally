package reporting

import (
	"bytes"
	"fmt"
	"image"
	"io"
	"strconv"
	"strings"
	"time"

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

// PagePrintable includes the standalone exportPdf actions on the US reports.
func PagePrintable(key string) bool {
	switch key {
	case "reports.sales-by-customer", "reports.sales-by-item", "reports.sales-by-rep",
		"reports.purchases-by-vendor", "reports.purchases-by-item", "reports.open-invoices",
		"reports.open-bills", "reports.sales-tax", "reports.form-1099",
		"reports.contact-statement", "reports.vendor-activity", "reports.statement-of-operations",
		"reports.statement-of-financial-position", "reports.statement-of-changes-in-net-assets",
		"payroll.reports.register":
		return true
	default:
		return Printable(key)
	}
}

func Label(key string) string {
	if label, ok := combinedLabels[key]; ok {
		return label
	}
	for _, category := range catalog {
		for _, report := range category.Reports {
			if report.Key == key {
				return report.Label
			}
		}
	}
	return key
}

var combinedLabels = map[string]string{
	"report-groups.income-statement": "Combined Income Statement",
	"report-groups.balance-sheet":    "Combined Balance Sheet",
	"report-groups.cash-flow":        "Combined Cash Flow Statement",
	"report-groups.trial-balance":    "Combined Trial Balance",
}

// PackageReport is one rendered report inside a management package.
type PackageReport struct {
	Label  string
	Result Result
}

// ReportPackage is the input of the management-package PDF. It mirrors the
// cover, preliminary notes, table of contents, reports and end notes Laravel's
// ManagementReportBuilder merges, using this package's single PDF renderer
// rather than a second one.
type ReportPackage struct {
	Company     string
	Title       string
	Subtitle    string
	Period      string
	Comparison  string
	ShowCover   bool
	ShowTOC     bool
	Preliminary string
	EndNotes    string
	Logo        []byte
	LogoHeight  float64
	Reports     []PackageReport
}

func PrintPDF(out io.Writer, company string, report Result) error {
	return PrintPDFAt(out, company, report, time.Time{})
}

// PrintPDFAt is PrintPDF with fixed PDF creation and modification times, for
// verification artifacts that must come out the same on every run.
func PrintPDFAt(out io.Writer, company string, report Result, created time.Time) error {
	pdf, width := newReportPDF(company)
	pdf.SetTitle(Label(report.Key), true)
	if !created.IsZero() {
		pdf.SetCreationDate(created)
		pdf.SetModificationDate(created)
	}
	pdf.SetHeaderFunc(reportHeader(pdf, width, company, report))
	pdf.AddPage()
	if err := renderReportTables(pdf, width, report); err != nil {
		return err
	}
	return pdf.Output(out)
}

// PrintPackagePDF builds a management report package with a cover page, an
// optional preliminary page, a table of contents with page numbers, each
// selected report and optional end notes. Page numbers require the report
// pages to be laid out before the table of contents is written, so the layout
// runs twice: once to learn where every report starts and once to produce the
// final document.
func PrintPackagePDF(out io.Writer, pkg ReportPackage) error {
	var entries []tocEntry
	if pkg.ShowTOC {
		for _, report := range pkg.Reports {
			entries = append(entries, tocEntry{Label: report.Label})
		}
		// The first layout holds the same list, so the list takes the same pages.
		starts, err := packageLayout(pkg, entries)
		if err != nil {
			return err
		}
		for i := range entries {
			entries[i].Page = starts[i]
		}
	}
	return packageLayoutOutput(out, pkg, entries)
}

type tocEntry struct {
	Label string
	Page  int
}

func packageLayout(pkg ReportPackage, entries []tocEntry) ([]int, error) {
	pdf, width := newReportPDF(pkg.Company)
	starts := make([]int, 0, len(pkg.Reports))
	if err := writePackageBody(pdf, width, pkg, entries, &starts); err != nil {
		return nil, err
	}
	var discard discardWriter
	if err := pdf.Output(&discard); err != nil {
		return nil, err
	}
	return starts, nil
}

func packageLayoutOutput(out io.Writer, pkg ReportPackage, entries []tocEntry) error {
	pdf, width := newReportPDF(pkg.Company)
	if err := writePackageBody(pdf, width, pkg, entries, nil); err != nil {
		return err
	}
	return pdf.Output(out)
}

type discardWriter struct{}

func (*discardWriter) Write(p []byte) (int, error) { return len(p), nil }

func writePackageBody(pdf *fpdf.Fpdf, width float64, pkg ReportPackage, entries []tocEntry, starts *[]int) error {
	pdf.SetTitle(pkg.Title, true)
	if pkg.ShowCover {
		writeCover(pdf, width, pkg)
	}
	if strings.TrimSpace(pkg.Preliminary) != "" {
		writeNotes(pdf, width, "Preliminary Notes", pkg.Preliminary)
	}
	if len(entries) > 0 {
		writeTOC(pdf, width, pkg.Company, entries)
	}
	for _, report := range pkg.Reports {
		if starts != nil {
			*starts = append(*starts, pdf.PageCount()+1)
		}
		pdf.SetHeaderFunc(reportHeader(pdf, width, pkg.Company, report.Result))
		pdf.AddPage()
		if err := renderReportTables(pdf, width, report.Result); err != nil {
			return err
		}
	}
	if strings.TrimSpace(pkg.EndNotes) != "" {
		writeNotes(pdf, width, "End Notes", pkg.EndNotes)
	}
	if pdf.PageCount() == 0 {
		pdf.SetHeaderFunc(func() {})
		pdf.AddPage()
	}
	return nil
}

func writeCover(pdf *fpdf.Fpdf, width float64, pkg ReportPackage) {
	pdf.SetHeaderFunc(func() {})
	pdf.AddPage()
	pdf.SetAutoPageBreak(true, 15)
	defer pdf.SetAutoPageBreak(false, 0)
	_, pageHeight := pdf.GetPageSize()
	top := pageHeight * 0.32
	pdf.SetY(top)
	if len(pkg.Logo) > 0 {
		cfg, format, err := image.DecodeConfig(bytes.NewReader(pkg.Logo))
		if err == nil && cfg.Width > 0 && cfg.Height > 0 {
			height := pkg.LogoHeight
			if height <= 0 {
				height = 24
			}
			logoWidth := height * float64(cfg.Width) / float64(cfg.Height)
			if logoWidth > width*0.5 {
				logoWidth = width * 0.5
				height = logoWidth * float64(cfg.Height) / float64(cfg.Width)
			}
			if pdf.RegisterImageOptionsReader("package-logo", fpdf.ImageOptions{ImageType: format}, bytes.NewReader(pkg.Logo)) != nil {
				pdf.ImageOptions("package-logo", width/2+10-logoWidth/2, pdf.GetY(), logoWidth, height, false, fpdf.ImageOptions{ImageType: format}, 0, "")
				pdf.Ln(height + 12)
			}
		}
	}
	pdf.SetFont("Go", "B", 12)
	pdf.SetTextColor(107, 114, 128)
	pdf.CellFormat(width, 8, strings.ToUpper(pkg.Company), "", 1, "C", false, 0, "")
	pdf.SetTextColor(31, 41, 55)
	pdf.SetFont("Go", "B", 26)
	pdf.MultiCell(width, 12, pkg.Title, "", "C", false)
	if strings.TrimSpace(pkg.Subtitle) != "" {
		pdf.SetFont("Go", "", 14)
		pdf.SetTextColor(75, 85, 99)
		pdf.MultiCell(width, 8, pkg.Subtitle, "", "C", false)
	}
	pdf.Ln(6)
	pdf.SetDrawColor(209, 213, 219)
	pdf.SetLineWidth(0.6)
	pdf.Line(width/2+10-60, pdf.GetY(), width/2+10+60, pdf.GetY())
	pdf.Ln(10)
	pdf.SetFont("Go", "", 12)
	pdf.SetTextColor(55, 65, 81)
	pdf.CellFormat(width, 7, pkg.Period, "", 1, "C", false, 0, "")
	if strings.TrimSpace(pkg.Comparison) != "" {
		pdf.SetFont("Go", "", 10)
		pdf.SetTextColor(107, 114, 128)
		pdf.CellFormat(width, 7, "Compared to "+pkg.Comparison, "", 1, "C", false, 0, "")
	}
}

func writeNotes(pdf *fpdf.Fpdf, width float64, heading, text string) {
	pdf.SetHeaderFunc(func() {})
	pdf.AddPage()
	pdf.SetAutoPageBreak(true, 15)
	defer pdf.SetAutoPageBreak(false, 0)
	pdf.SetFont("Go", "B", 16)
	pdf.CellFormat(width, 10, heading, "", 1, "", false, 0, "")
	pdf.SetFont("Go", "", 11)
	pdf.MultiCell(width, 6, text, "", "", false)
}

func writeTOC(pdf *fpdf.Fpdf, width float64, company string, entries []tocEntry) {
	pdf.SetHeaderFunc(func() {})
	pdf.AddPage()
	pdf.SetAutoPageBreak(true, 15)
	defer pdf.SetAutoPageBreak(false, 0)
	pdf.SetFont("Go", "B", 18)
	pdf.CellFormat(width, 12, "Table of Contents", "", 1, "", false, 0, "")
	pdf.SetFont("Go", "", 10)
	pdf.SetTextColor(75, 85, 99)
	pdf.CellFormat(width, 6, company, "", 1, "", false, 0, "")
	pdf.SetTextColor(31, 41, 55)
	pdf.Ln(4)
	for i, entry := range entries {
		pdf.SetFont("Go", "", 11)
		pdf.CellFormat(10, 8, fmt.Sprintf("%d.", i+1), "", 0, "", false, 0, "")
		pdf.CellFormat(width-25, 8, entry.Label, "", 0, "", false, 0, "")
		pdf.CellFormat(15, 8, fmt.Sprint(entry.Page), "", 1, "R", false, 0, "")
		pdf.SetDrawColor(229, 231, 235)
		pdf.Line(10, pdf.GetY(), 10+width, pdf.GetY())
		pdf.Ln(1)
	}
}

func newReportPDF(company string) (*fpdf.Fpdf, float64) {
	pdf := fpdf.New("L", "mm", "Letter", "")
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	pdf.SetMargins(10, 10, 10)
	pdf.SetAutoPageBreak(false, 0)
	pageWidth, _ := pdf.GetPageSize()
	return pdf, pageWidth - 20
}

func reportHeader(pdf *fpdf.Fpdf, width float64, company string, report Result) func() {
	return func() {
		pdf.SetFont("Go", "B", 14)
		pdf.CellFormat(width, 8, company+"  |  "+Label(report.Key), "", 1, "", false, 0, "")
		pdf.SetFont("Go", "", 9)
		pdf.CellFormat(width, 6, strings.TrimSpace(printPeriod(report)+"  "+report.Currency), "", 1, "", false, 0, "")
		pdf.Ln(3)
	}
}

func renderReportTables(pdf *fpdf.Fpdf, width float64, report Result) error {
	_, pageHeight := pdf.GetPageSize()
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
	return nil
}

func printPeriod(report Result) string {
	p := report.Parameters
	switch {
	case p.AsOf != "":
		return p.AsOf
	case report.Key == "reports.form-1099" && p.Year != 0:
		return strconv.Itoa(p.Year)
	case p.Start != "":
		return p.Start + " to " + p.End
	default:
		return ""
	}
}
