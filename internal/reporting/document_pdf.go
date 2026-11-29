package reporting

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"strconv"
	"strings"
	"time"

	"codeberg.org/go-pdf/fpdf"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/companies"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

type DocumentColumn struct {
	Label   string
	Weight  float64
	Numeric bool
}

type documentText struct{ label, value string }

type DocumentPDF struct {
	Title, Number, Date, Currency, Company, RecipientLabel, Recipient string
	Address, CompanyAddress, ShipTo, Notes                            []string
	Columns                                                           []DocumentColumn
	Rows                                                              [][]string
	Cheque, HideZeroQuantity                                          bool
	details, totals                                                   []documentText
	aging                                                             []documentText
	summaryRows                                                       map[int]documentText
	lineKeys                                                          []string
	logo                                                              []byte
	showLogo                                                          bool
	layout                                                            string
	chequeAmount                                                      int64
	totalCents                                                        int64
	footer, paymentInstructions                                       string
	accent                                                            string
	legalName, phone, email, website, taxNumber                       string
	showCompanyName, showLegalName, showCompanyAddress                bool
	showCompanyPhone, showCompanyEmail, showCompanyWebsite            bool
	showTaxNumber                                                     bool
	showItem, showQuantity, showUnit, showServiceDate, showTax        bool
	ChequeOffsetX, ChequeOffsetY                                      float64
}

type documentPDFSettings struct {
	AddressLine1      string `json:"address_line1"`
	AddressLine2      string `json:"address_line2"`
	AddressCity       string `json:"address_city"`
	AddressPostalCode string `json:"address_postal_code"`
	InvoiceLayout     string `json:"invoice_layout"`
	InvoiceSettings   struct {
		ShowLogo            *bool               `json:"show_logo"`
		ShowCompanyName     *bool               `json:"show_company_name"`
		ShowLegalName       *bool               `json:"show_legal_name"`
		ShowCompanyAddress  *bool               `json:"show_company_address"`
		ShowCompanyPhone    *bool               `json:"show_company_phone"`
		ShowCompanyEmail    *bool               `json:"show_company_email"`
		ShowCompanyWebsite  *bool               `json:"show_company_website"`
		ShowTaxNumber       *bool               `json:"show_tax_number"`
		ShowItem            *bool               `json:"show_item_column"`
		ShowQuantity        *bool               `json:"show_qty_column"`
		ShowUnit            *bool               `json:"show_unit_column"`
		ShowTax             *bool               `json:"show_tax_column"`
		ShowServiceDate     bool                `json:"show_service_date_column"`
		HideZeroQuantity    bool                `json:"hide_zero_qty_lines"`
		Footer              string              `json:"footer_message"`
		PaymentInstructions string              `json:"payment_instructions"`
		StatementColumns    map[string][]string `json:"statement_columns"`
	} `json:"invoice_settings"`
}

func loadDocumentPDFSettings(company *core.Record) documentPDFSettings {
	var settings documentPDFSettings
	_ = company.UnmarshalJSONField("settings", &settings)
	return settings
}

func NewDocumentPDF(company *core.Record, title, number string) DocumentPDF {
	settings := loadDocumentPDFSettings(company)
	view := settings.InvoiceSettings
	doc := DocumentPDF{
		Company: company.GetString("name"), Currency: company.GetString("currency_code"), Title: title, Number: number,
		CompanyAddress: documentAddressLines(settings.AddressLine1, settings.AddressLine2, settings.AddressCity,
			company.GetString("address_region"), settings.AddressPostalCode, company.GetString("address_country")),
		ChequeOffsetX: company.GetFloat("cheque_offset_x"), ChequeOffsetY: company.GetFloat("cheque_offset_y"),
		footer: view.Footer, showItem: defaultDocumentOption(view.ShowItem), showQuantity: defaultDocumentOption(view.ShowQuantity),
		showUnit: defaultDocumentOption(view.ShowUnit), showServiceDate: view.ShowServiceDate, showTax: view.ShowTax != nil && *view.ShowTax,
		legalName: company.GetString("legal_name"), phone: company.GetString("phone"), email: company.GetString("email"),
		website: company.GetString("website"), taxNumber: company.GetString("tax_number"),
		showCompanyName: defaultDocumentOption(view.ShowCompanyName), showLegalName: view.ShowLegalName != nil && *view.ShowLegalName,
		showCompanyAddress: defaultDocumentOption(view.ShowCompanyAddress), showCompanyPhone: defaultDocumentOption(view.ShowCompanyPhone),
		showCompanyEmail:   view.ShowCompanyEmail != nil && *view.ShowCompanyEmail,
		showCompanyWebsite: view.ShowCompanyWebsite != nil && *view.ShowCompanyWebsite,
		showTaxNumber:      defaultDocumentOption(view.ShowTaxNumber),
	}
	if title == "Invoice" {
		doc.layout = settings.InvoiceLayout
		doc.HideZeroQuantity = view.HideZeroQuantity
		doc.paymentInstructions = view.PaymentInstructions
	}
	doc.showLogo = defaultDocumentOption(view.ShowLogo)
	return doc
}

// LoadLogo reads the company's document logo from protected storage at render
// time, falling back to the workspace logo when no document logo is set, like
// Laravel's Company::documentLogoDataUri. It does nothing when the invoice
// settings hide the logo.
func (doc *DocumentPDF) LoadLogo(app core.App, company *core.Record) {
	if !doc.showLogo || app == nil || company == nil {
		return
	}
	kind := companies.BrandingDocumentLogo
	if strings.TrimSpace(company.GetString(kind)) == "" {
		kind = companies.BrandingLogo
	}
	if data, _, err := companies.BrandingLogoBytes(app, company, kind); err == nil && len(data) > 0 {
		doc.logo = data
	}
}

func defaultDocumentOption(option *bool) bool { return option == nil || *option }

func (doc *DocumentPDF) AddDetail(label, value string) {
	if value = strings.TrimSpace(value); value != "" {
		doc.details = append(doc.details, documentText{label, value})
	}
}

func (doc *DocumentPDF) AddTotal(label string, cents int64) {
	if doc.Cheque && label == "Total" {
		doc.chequeAmount = cents
	}
	doc.totalCents = cents
	doc.totals = append(doc.totals, documentText{label, DocumentMoney(cents)})
}

// TotalCents is the most recent total AddTotal recorded, which is the balance
// an invoice or statement email quotes.
func (doc DocumentPDF) TotalCents() int64 { return doc.totalCents }

// ApplyFormStyle applies a sales-form template over the company print settings:
// its layout, logo visibility, accent colour and (when set) footer message.
// Laravel's InvoicePdfRenderer uses the same precedence.
func (doc *DocumentPDF) ApplyFormStyle(layout string, showLogo bool, accentColor, footerMessage string) {
	switch strings.TrimSpace(layout) {
	case "classic", "airy":
		doc.layout = strings.TrimSpace(layout)
	}
	doc.showLogo = showLogo
	accentColor = strings.TrimSpace(accentColor)
	if len(accentColor) == 7 && accentColor[0] == '#' {
		if _, err := strconv.ParseUint(accentColor[1:], 16, 32); err == nil {
			doc.accent = accentColor
		}
	}
	if footerMessage = strings.TrimSpace(footerMessage); footerMessage != "" {
		doc.footer = footerMessage
	}
}

// accentRGB returns the style accent as plain RGB triplets.
func (doc DocumentPDF) accentRGB() (int, int, int, bool) {
	if len(doc.accent) != 7 {
		return 0, 0, 0, false
	}
	value, err := strconv.ParseUint(doc.accent[1:], 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return int(value >> 16 & 0xff), int(value >> 8 & 0xff), int(value & 0xff), true
}

func (doc DocumentPDF) accentTint() (int, int, int, bool) {
	r, g, b, ok := doc.accentRGB()
	if !ok {
		return 0, 0, 0, false
	}
	tint := func(component int) int { return int(float64(component)*0.1 + 255*0.9 + 0.5) }
	return tint(r), tint(g), tint(b), true
}

func (doc *DocumentPDF) addSummaryRow(label, balance string) {
	if doc.summaryRows == nil {
		doc.summaryRows = make(map[int]documentText)
	}
	doc.summaryRows[len(doc.Rows)] = documentText{label, balance}
	doc.Rows = append(doc.Rows, nil)
}

func (doc *DocumentPDF) ConfigureLineColumns() {
	for _, column := range []struct {
		key    string
		column DocumentColumn
		show   bool
	}{
		{"item", DocumentColumn{"Item", 2, false}, doc.showItem},
		{"date", DocumentColumn{"Service Date", 2, false}, doc.showServiceDate},
		{"description", DocumentColumn{"Description", 5, false}, true},
		{"quantity", DocumentColumn{"Qty", 1.5, true}, doc.showQuantity},
		{"unit", DocumentColumn{"Unit Price", 2, true}, doc.showUnit},
		{"tax", DocumentColumn{"Tax", 1.5, false}, doc.showTax},
		{"amount", DocumentColumn{"Amount", 2, true}, true},
	} {
		if column.show {
			doc.Columns = append(doc.Columns, column.column)
			doc.lineKeys = append(doc.lineKeys, column.key)
		}
	}
}

func (doc *DocumentPDF) AddLine(values map[string]string) {
	row := make([]string, 0, len(doc.lineKeys))
	for _, key := range doc.lineKeys {
		row = append(row, values[key])
	}
	doc.Rows = append(doc.Rows, row)
}

func DocumentDate(date string) string {
	if date == "" {
		return ""
	}
	if parsed, err := time.Parse(time.DateOnly, date); err == nil {
		return parsed.Format("1/2/2006")
	}
	return date
}

func DocumentMoney(cents int64) string {
	sign := ""
	dollars, remainder := cents/100, cents%100
	if cents < 0 {
		sign = "-"
		dollars, remainder = -dollars, -remainder
	}
	whole := fmt.Sprint(dollars)
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	return fmt.Sprintf("%s%s.%02d", sign, whole, remainder)
}

func DocumentQuantity(value string) string {
	if strings.Contains(value, ".") {
		return strings.TrimRight(strings.TrimRight(value, "0"), ".")
	}
	return value
}

func DocumentContact(contact *core.Record, prefix string) (string, []string) {
	if contact == nil {
		return "", nil
	}
	return contact.GetString("display_name"), DocumentAddress(contact, prefix)
}

func DocumentAddress(record *core.Record, prefix string) []string {
	if record == nil {
		return nil
	}
	return documentAddressLines(record.GetString(prefix+"_line1"), record.GetString(prefix+"_line2"),
		record.GetString(prefix+"_city"), record.GetString(prefix+"_region"), record.GetString(prefix+"_postal_code"), record.GetString(prefix+"_country"))
}

func documentAddressLines(line1, line2, city, region, postal, country string) []string {
	var lines []string
	if region != "" && city != "" {
		city += ","
	}
	local := strings.Join(strings.Fields(city+" "+region+" "+postal), " ")
	if country == "US" {
		country = ""
	}
	for _, value := range []string{line1, line2, local, country} {
		if value = strings.TrimSpace(value); value != "" {
			lines = append(lines, value)
		}
	}
	return lines
}

func PrintDocumentPDF(out io.Writer, doc DocumentPDF) error {
	pdf := fpdf.New("P", "mm", "Letter", "")
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	pdf.SetMargins(12, 12, 12)
	pdf.SetAutoPageBreak(true, 12)
	pdf.SetTitle(strings.TrimSpace(doc.Title+" "+doc.Number), true)
	pageWidth, pageHeight := pdf.GetPageSize()
	width := pageWidth - 24
	pdf.AddPage()
	if doc.Cheque {
		printChequeVoucher(pdf, doc, width, pageHeight)
		return pdf.Output(out)
	}
	pdf.SetTextColor(28, 40, 54)
	if len(doc.logo) != 0 {
		cfg, format, err := image.DecodeConfig(bytes.NewReader(doc.logo))
		if err == nil && (format == "png" || format == "jpeg") {
			img := fpdf.ImageOptions{ImageType: format}
			pdf.RegisterImageOptionsReader("company-logo", img, bytes.NewReader(doc.logo))
			if doc.layout != "airy" {
				imgWidth := min(50, 18*float64(cfg.Width)/float64(cfg.Height))
				imgHeight := imgWidth * float64(cfg.Height) / float64(cfg.Width)
				pdf.ImageOptions("company-logo", 12, pdf.GetY(), imgWidth, imgHeight, true, img, 0, "")
			}
		}
	}
	if doc.layout == "airy" {
		printAiryInvoice(pdf, doc, width, pageHeight)
		return pdf.Output(out)
	}
	titleSize, titleHeight := 22.0, 11.0
	if r, g, b, ok := doc.accentRGB(); ok {
		pdf.SetTextColor(r, g, b)
	}
	pdf.SetFont("Go", "B", titleSize)
	pdf.MultiCell(width, titleHeight, strings.TrimSpace(doc.Title+" "+doc.Number), "", "L", false)
	pdf.SetTextColor(28, 40, 54)
	pdf.SetFont("Go", "B", 11)
	if doc.showCompanyName {
		pdf.MultiCell(width, 5, doc.Company, "", "L", false)
	}
	pdf.SetFont("Go", "", 9)
	if doc.showLegalName && strings.TrimSpace(doc.legalName) != "" {
		pdf.MultiCell(width, 4, doc.legalName, "", "L", false)
	}
	if doc.showCompanyAddress {
		for _, line := range doc.CompanyAddress {
			pdf.MultiCell(width, 4, line, "", "L", false)
		}
	}
	for _, contact := range []struct {
		show  bool
		value string
	}{
		{doc.showCompanyPhone, doc.phone},
		{doc.showCompanyEmail, doc.email},
		{doc.showCompanyWebsite, doc.website},
	} {
		if contact.show && strings.TrimSpace(contact.value) != "" {
			pdf.MultiCell(width, 4, contact.value, "", "L", false)
		}
	}
	if doc.showTaxNumber && strings.TrimSpace(doc.taxNumber) != "" {
		pdf.MultiCell(width, 4, "Tax No. "+doc.taxNumber, "", "L", false)
	}
	pdf.Ln(5)
	if doc.Date != "" {
		pdf.MultiCell(width, 5, "Date  "+doc.Date, "", "L", false)
	}
	for _, detail := range doc.details {
		pdf.MultiCell(width, 5, detail.label+"  "+detail.value, "", "L", false)
	}
	pdf.Ln(3)
	for _, block := range []struct {
		label, name string
		lines       []string
	}{
		{doc.RecipientLabel, doc.Recipient, doc.Address}, {"Ship To", "", doc.ShipTo},
	} {
		if block.name == "" && len(block.lines) == 0 {
			continue
		}
		pdf.SetFont("Go", "B", 10)
		pdf.MultiCell(width, 5, block.label, "", "L", false)
		pdf.SetFont("Go", "", 9)
		for _, line := range append([]string{block.name}, block.lines...) {
			if line != "" {
				pdf.MultiCell(width, 4.5, line, "", "L", false)
			}
		}
		pdf.Ln(3)
	}
	printDocumentTable(pdf, width, pageHeight-12, doc)
	pdf.Ln(4)
	printStatementAging(pdf, width, doc.aging)
	printDocumentTotals(pdf, width, doc)
	for _, note := range doc.Notes {
		pdf.Ln(3)
		pdf.MultiCell(width, 5, note, "", "L", false)
	}
	for _, text := range []string{doc.paymentInstructions, doc.footer} {
		if text != "" {
			pdf.Ln(4)
			pdf.MultiCell(width, 5, text, "", "L", false)
		}
	}
	return pdf.Output(out)
}

func printDocumentTotals(pdf *fpdf.Fpdf, width float64, doc DocumentPDF) {
	for index, total := range doc.totals {
		style := ""
		if index == len(doc.totals)-1 {
			style = "B"
			if r, g, b, ok := doc.accentRGB(); ok {
				pdf.SetDrawColor(r, g, b)
				pdf.SetLineWidth(0.5)
				pdf.Line(width*.72+1, pdf.GetY(), width-1, pdf.GetY())
			}
		}
		pdf.SetFont("Go", style, 10)
		pdf.CellFormat(width*.72, 6, total.label, "", 0, "R", false, 0, "")
		pdf.CellFormat(width*.28, 6, total.value+" "+doc.Currency, "", 1, "R", false, 0, "")
	}
	pdf.SetDrawColor(0, 0, 0)
	pdf.SetLineWidth(0.2)
}

func printStatementAging(pdf *fpdf.Fpdf, width float64, aging []documentText) {
	if len(aging) == 0 {
		return
	}
	_, height := pdf.GetPageSize()
	if pdf.GetY()+16 > height-12 {
		pdf.AddPage()
	}
	columnWidth := width / float64(len(aging))
	pdf.SetFillColor(232, 237, 244)
	pdf.SetFont("Go", "B", 8.5)
	for _, bucket := range aging {
		pdf.CellFormat(columnWidth, 6, bucket.label, "", 0, "R", true, 0, "")
	}
	pdf.Ln(6)
	pdf.SetFont("Go", "", 9)
	for _, bucket := range aging {
		pdf.CellFormat(columnWidth, 6, bucket.value, "", 0, "R", false, 0, "")
	}
	pdf.Ln(6)
}

func printDocumentTable(pdf *fpdf.Fpdf, width, bottom float64, doc DocumentPDF) {
	columns := doc.Columns
	if len(columns) == 0 || len(doc.Rows) == 0 {
		return
	}
	var totalWeight float64
	for _, column := range columns {
		totalWeight += column.Weight
	}
	widths, headers := make([]float64, len(columns)), make([]string, len(columns))
	for i, column := range columns {
		widths[i] = width * column.Weight / totalWeight
		headers[i] = column.Label
	}
	const lineHeight = 4.5
	wrap := func(cells []string) ([][]string, int) {
		wrapped, count := make([][]string, len(columns)), 1
		for i, cell := range cells {
			wrapped[i] = pdf.SplitText(cell, widths[i]-2)
			count = max(count, len(wrapped[i]))
		}
		return wrapped, count
	}
	draw := func(cells [][]string, row int, header bool) {
		for i, column := range columns {
			value, align := "", "L"
			if row < len(cells[i]) {
				value = cells[i][row]
			}
			if column.Numeric {
				align = "R"
			}
			pdf.CellFormat(widths[i], lineHeight, value, "", 0, align, header, 0, "")
		}
		pdf.Ln(lineHeight)
	}
	header := func() {
		pdf.SetFont("Go", "B", 8.5)
		if r, g, b, ok := doc.accentTint(); ok {
			pdf.SetFillColor(r, g, b)
		} else {
			pdf.SetFillColor(232, 237, 244)
		}
		wrapped, count := wrap(headers)
		if pdf.GetY()+lineHeight*float64(count+1) > bottom {
			pdf.AddPage()
		}
		for i := range count {
			draw(wrapped, i, true)
		}
		pdf.SetFont("Go", "", 9)
	}
	header()
	for index, row := range doc.Rows {
		if summary, ok := doc.summaryRows[index]; ok {
			if pdf.GetY()+lineHeight > bottom {
				pdf.AddPage()
				header()
			}
			amountWidth := widths[len(widths)-1]
			pdf.SetFont("Go", "B", 9)
			pdf.CellFormat(width-amountWidth, lineHeight, summary.label, "", 0, "L", false, 0, "")
			pdf.CellFormat(amountWidth, lineHeight, summary.value, "", 1, "R", false, 0, "")
			pdf.SetFont("Go", "", 9)
			continue
		}
		wrapped, count := wrap(row)
		for i := range count {
			if pdf.GetY()+lineHeight > bottom {
				pdf.AddPage()
				header()
			}
			draw(wrapped, i, false)
		}
	}
}

func chequeWords(cents int64) string {
	units := [...]string{"", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten", "Eleven", "Twelve", "Thirteen", "Fourteen", "Fifteen", "Sixteen", "Seventeen", "Eighteen", "Nineteen"}
	tens := [...]string{"", "", "Twenty", "Thirty", "Forty", "Fifty", "Sixty", "Seventy", "Eighty", "Ninety"}
	scales := [...]string{"", " Thousand", " Million", " Billion", " Trillion"}
	var words []string
	dollars := cents / 100
	for index := 0; dollars > 0; index++ {
		n := dollars % 1000
		dollars /= 1000
		if n == 0 {
			continue
		}
		var part []string
		if n >= 100 {
			part = append(part, units[n/100]+" Hundred")
			n %= 100
		}
		if n >= 20 {
			part = append(part, strings.TrimRight(tens[n/10]+"-"+units[n%10], "-"))
		} else if n != 0 {
			part = append(part, units[n])
		}
		words = append([]string{strings.Join(part, " ") + scales[index]}, words...)
	}
	if len(words) == 0 {
		words = append(words, "Zero")
	}
	return fmt.Sprintf("%s and %02d/100 Dollars", strings.Join(words, " "), cents%100)
}

func printChequeVoucher(pdf *fpdf.Fpdf, doc DocumentPDF, width, pageHeight float64) {
	// Company calibration is in points; the page is in millimetres. The margin
	// moves every field sideways and the vertical offset moves all three parts.
	const pointsToMM = 25.4 / 72
	left, down := 12+doc.ChequeOffsetX*pointsToMM, doc.ChequeOffsetY*pointsToMM
	pdf.SetLeftMargin(left)
	pdf.SetXY(left, pdf.GetY()+down)
	total := doc.totals[len(doc.totals)-1].value
	pdf.SetFont("Go", "B", 13)
	pdf.CellFormat(width*.7, 7, doc.Company, "", 0, "L", false, 0, "")
	pdf.CellFormat(width*.3, 7, "Cheque "+doc.Number, "", 1, "R", false, 0, "")
	pdf.SetFont("Go", "", 10)
	for _, field := range doc.details {
		if field.label == "Bank Account" || field.label == "Paid From" {
			pdf.CellFormat(width*.65, 5, field.value, "", 0, "L", false, 0, "")
			break
		}
	}
	pdf.CellFormat(0, 5, "Date  "+doc.Date, "", 1, "R", false, 0, "")
	pdf.Ln(3)
	pdf.CellFormat(width*.76, 7, "Pay to the order of  "+doc.Recipient, "B", 0, "L", false, 0, "")
	pdf.CellFormat(width*.24, 7, "$"+total, "B", 1, "R", false, 0, "")
	pdf.MultiCell(width, 7, "*****"+chequeWords(doc.chequeAmount), "B", "L", false)
	for _, line := range doc.Address {
		pdf.MultiCell(width, 4.3, line, "", "L", false)
	}
	pdf.Ln(2)
	if len(doc.Notes) > 0 {
		pdf.CellFormat(width*.61, 5, "Memo  "+doc.Notes[0], "", 0, "L", false, 0, "")
	}
	pdf.CellFormat(0, 5, "Authorized signature ___________________", "", 1, "R", false, 0, "")
	for i := 1; i <= 2; i++ {
		top := 12 + down + (pageHeight-24)*float64(i)/3
		if pdf.GetY() > top+1 {
			pdf.AddPage()
			top = 12 + down
		}
		pdf.SetY(top)
		pdf.Line(left, top, left+width, top)
		pdf.SetFont("Go", "B", 10)
		pdf.CellFormat(width, 7, "Cheque "+doc.Number+"   "+doc.Date+"   "+doc.Recipient, "", 1, "", false, 0, "")
		printDocumentTable(pdf, width, pageHeight-12, doc)
		printDocumentTotals(pdf, width, doc)
	}
}

// printAiryInvoice ports Laravel's pdf/invoices/airy layout: sender top left
// and logo top right, a large INVOICE title, bill-to beside the invoice meta,
// a tinted ACTIVITY band, a dotted rule, then the customer message and payment
// instructions beside the balance due. It is a distinct two-column page, not a
// larger-spaced classic invoice.
func printAiryInvoice(pdf *fpdf.Fpdf, doc DocumentPDF, width, pageHeight float64) {
	pdf.SetSubject("Airy invoice layout", false)
	margin := 12.0
	left := width * 0.56
	accent := func() (int, int, int) {
		if r, g, b, ok := doc.accentRGB(); ok {
			return r, g, b
		}
		return 28, 40, 54
	}
	drawLogo := func() {
		if len(doc.logo) == 0 {
			return
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(doc.logo))
		if err != nil || (format != "png" && format != "jpeg") {
			return
		}
		img := fpdf.ImageOptions{ImageType: format}
		imgWidth := min(50, 18*float64(cfg.Width)/float64(cfg.Height))
		imgHeight := imgWidth * float64(cfg.Height) / float64(cfg.Width)
		pdf.ImageOptions("company-logo", margin+width-imgWidth, margin, imgWidth, imgHeight, true, img, 0, "")
	}
	pdf.SetTextColor(17, 24, 39)
	pdf.SetFont("Go", "", 9)
	y := pdf.GetY()
	if doc.showCompanyName {
		pdf.SetFont("Go", "B", 11)
		pdf.MultiCell(left, 5, doc.Company, "", "L", false)
	}
	pdf.SetFont("Go", "", 9)
	if doc.showLegalName && strings.TrimSpace(doc.legalName) != "" {
		pdf.MultiCell(left, 4.5, doc.legalName, "", "L", false)
	}
	if doc.showCompanyAddress {
		for _, line := range doc.CompanyAddress {
			pdf.MultiCell(left, 4.5, line, "", "L", false)
		}
	}
	for _, contact := range []struct {
		show  bool
		value string
	}{
		{doc.showCompanyPhone, doc.phone},
		{doc.showCompanyEmail, doc.email},
		{doc.showCompanyWebsite, doc.website},
	} {
		if contact.show && strings.TrimSpace(contact.value) != "" {
			pdf.MultiCell(left, 4.5, contact.value, "", "L", false)
		}
	}
	if doc.showTaxNumber && strings.TrimSpace(doc.taxNumber) != "" {
		pdf.MultiCell(left, 4.5, "Tax No. "+doc.taxNumber, "", "L", false)
	}
	drawLogo()
	if pdf.GetY() < y+20 {
		pdf.SetY(y + 20)
	}
	pdf.Ln(6)
	r, g, b := accent()
	pdf.SetTextColor(r, g, b)
	pdf.SetFont("Go", "B", 26)
	pdf.CellFormat(width, 14, strings.ToUpper(doc.Title), "", 1, "L", false, 0, "")
	pdf.SetTextColor(17, 24, 39)

	// Bill-to on the left; invoice number and dates on the right.
	partyY := pdf.GetY() + 2
	pdf.SetFont("Go", "B", 8)
	pdf.CellFormat(left, 5, "INVOICE TO", "", 1, "L", false, 0, "")
	pdf.SetFont("Go", "", 9)
	partyEnd := pdf.GetY()
	for _, line := range append([]string{doc.Recipient}, doc.Address...) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		pdf.MultiCell(left, 4.5, line, "", "L", false)
	}
	partyEnd = pdf.GetY()
	pdf.SetY(partyY)
	meta := []string{"Invoice no.  " + doc.Number}
	if doc.Date != "" {
		meta = append(meta, "Date  "+doc.Date)
	}
	for _, detail := range doc.details {
		meta = append(meta, detail.label+"  "+detail.value)
	}
	for _, line := range meta {
		pdf.SetX(margin + left)
		pdf.CellFormat(width-left, 4.5, line, "", 1, "R", false, 0, "")
	}
	if pdf.GetY() < partyEnd {
		pdf.SetY(partyEnd)
	}
	pdf.Ln(5)
	pdf.SetDrawColor(17, 24, 39)
	pdf.SetLineWidth(0.25)
	pdf.Line(margin, pdf.GetY(), margin+width, pdf.GetY())
	pdf.Ln(6)

	// Activity band, relabeling the descriptive column like Laravel's layout.
	table := doc
	table.Columns = append([]DocumentColumn(nil), doc.Columns...)
	for i := range table.Columns {
		if !table.Columns[i].Numeric {
			table.Columns[i].Label = "Activity"
			break
		}
	}
	printDocumentTable(pdf, width, pageHeight-margin-22, table)
	pdf.Ln(2)
	pdf.SetDrawColor(107, 114, 128)
	pdf.SetLineWidth(0.2)
	pdf.SetDashPattern([]float64{0.6, 1.2}, 0)
	pdf.Line(margin, pdf.GetY(), margin+width, pdf.GetY())
	pdf.SetDashPattern([]float64{}, 0)
	pdf.SetDrawColor(0, 0, 0)
	pdf.Ln(5)

	// Message and payment instructions on the left, totals on the right.
	bottomY := pdf.GetY()
	rightX := margin + width*0.52
	rightWidth := width * 0.48
	pdf.SetXY(margin, bottomY)
	for _, note := range doc.Notes {
		pdf.SetFont("Go", "", 8.5)
		pdf.MultiCell(width*0.48, 4, note, "", "L", false)
	}
	if doc.paymentInstructions != "" && doc.TotalCents() > 0 {
		pdf.SetFont("Go", "B", 8)
		pdf.MultiCell(width*0.48, 4.5, "HOW TO PAY", "", "L", false)
		pdf.SetFont("Go", "", 8.5)
		pdf.MultiCell(width*0.48, 4, doc.paymentInstructions, "", "L", false)
	}
	leftEnd := pdf.GetY()
	for index, total := range doc.totals {
		pdf.SetXY(rightX, bottomY+float64(index)*5.5)
		pdf.SetFont("Go", "", 9)
		align := "R"
		labelWidth := rightWidth * 0.55
		valueWidth := rightWidth * 0.45
		if index == len(doc.totals)-1 {
			pdf.SetFont("Go", "B", 11)
			pdf.SetTextColor(r, g, b)
			pdf.CellFormat(labelWidth, 7, strings.ToUpper(total.label), "", 0, "L", false, 0, "")
			pdf.CellFormat(valueWidth, 7, doc.Currency+" "+total.value, "", 1, align, false, 0, "")
			pdf.SetTextColor(17, 24, 39)
			continue
		}
		pdf.CellFormat(labelWidth, 5.5, total.label, "", 0, "L", false, 0, "")
		pdf.CellFormat(valueWidth, 5.5, total.value, "", 1, align, false, 0, "")
	}
	if pdf.GetY() < leftEnd {
		pdf.SetY(leftEnd)
	}
	if doc.footer != "" {
		pdf.SetY(pageHeight - margin - 8)
		pdf.SetFont("Go", "", 8)
		pdf.SetTextColor(75, 85, 99)
		pdf.MultiCell(width, 4, doc.footer, "", "C", false)
	}
}
