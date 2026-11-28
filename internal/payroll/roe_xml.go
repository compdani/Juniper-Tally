package payroll

import (
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

type ROEPeriod struct {
	PeriodEnd              string  `json:"period_end" db:"period_end"`
	InsurableHours         float64 `json:"insurable_hours" db:"insurable_hours"`
	InsurableEarningsCents int64   `json:"insurable_earnings_cents" db:"insurable_earnings_cents"`
}

type ROE struct {
	Employee                    string      `json:"employee"`
	FirstDay                    string      `json:"first_day"`
	LastDay                     string      `json:"last_day"`
	FinalPeriodEnd              string      `json:"final_period_end"`
	PayPeriodType               string      `json:"pay_period_type"`
	Reason                      string      `json:"reason"`
	TotalInsurableHours         float64     `json:"total_insurable_hours"`
	TotalInsurableEarningsCents int64       `json:"total_insurable_earnings_cents"`
	Block15BPeriods             int         `json:"block_15b_periods"`
	Periods                     []ROEPeriod `json:"periods"`
}

type ROEEmployee struct {
	FilingEmployee
	Reference, Occupation, Language string
}

var (
	roeCharset = regexp.MustCompile(`^[A-Za-z0-9 ÁÀÂÄÇÉÈÊËÍÌÎÏÓÒÔÖÚÙÛÜáàâäçéèêëíìîïóòôöúùûü"';%!)(*#\-+/$&@=?:~|^_\[{}\].,]$`)
	roeReason  = regexp.MustCompile(`^[AEDMGNK]$`)
)

func ROEXML(employer FilingEmployer, employee ROEEmployee, roe ROE, version string) ([]byte, error) {
	if !craPayrollAccountPattern.MatchString(employer.CRAAccount) ||
		strings.HasPrefix(employer.CRAAccount, "000000000") || strings.HasSuffix(employer.CRAAccount, "0000") {
		return nil, errors.New("set the CRA Business Number and RP payroll program account")
	}
	names := strings.Fields(employer.ContactName)
	phone := strings.ReplaceAll(employer.PhoneNumber, "-", "")
	if len(names) < 2 || len(employer.PhoneArea) != 3 || len(phone) != 7 {
		return nil, errors.New("set the payroll contact first name, last name and 10-digit phone number")
	}
	if len(roe.Periods) == 0 {
		return nil, errors.New("there is no posted pay for this employee")
	}
	if !roeReason.MatchString(roe.Reason) {
		return nil, errors.New("invalid reason for issuing a Record of Employment")
	}
	sin := employee.SIN
	if sin == "" {
		sin = "000000000"
	}
	address := employee.Address
	region := address.Province
	country := address.Country
	switch country {
	case "", "CA", "CAN":
		region = regionName(region)
		country = "Canada"
	case "US", "USA":
		country = "United States"
	}
	regionAndCountry := country
	if region != "" {
		regionAndCountry = region + ", " + country
	}
	postcode := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' {
			return -1
		}
		return unicode.ToUpper(r)
	}, address.Postal)
	block9 := element("B9",
		field("FN", roeText(employee.FirstName, 20)), field("LN", roeText(employee.LastName, 28)),
		field("A1", roeText(address.Line1+" "+address.Line2, 35)), field("A2", roeText(address.City, 35)),
		optionalField("A3", roeText(regionAndCountry, 35)), field("PC", truncateText(postcode, 10)),
	)
	recall := "U"
	if strings.Contains("EGM", roe.Reason) {
		recall = "N"
	}
	block15C := element("B15C")
	for i, period := range roe.Periods {
		p := element("PP", money("AMT", max(0, period.InsurableEarningsCents)))
		p.attrs = []xml.Attr{{Name: xml.Name{Local: "nbr"}, Value: strconv.Itoa(i + 1)}}
		block15C.children = append(block15C.children, p)
	}
	block16 := element("B16", field("CD", roe.Reason+"00"),
		field("FN", roeText(strings.Join(names[:len(names)-1], " "), 20)), field("LN", roeText(names[len(names)-1], 28)),
		field("AC", employer.PhoneArea), field("TEL", phone), optionalField("EXT", employer.PhoneExtension),
	)
	record := element("ROE",
		optionalField("B3", roeText(employee.Reference, 26)), field("B5", employer.CRAAccount),
		field("B6", roe.PayPeriodType), field("B8", sin), block9, field("B10", roe.FirstDay),
		field("B11", roe.LastDay), field("B12", roe.FinalPeriodEnd), optionalField("B13", roeText(employee.Occupation, 40)),
		element("B14", field("CD", recall)),
		field("B15A", strconv.FormatInt(int64(math.Ceil(math.Round(roe.TotalInsurableHours*100)/100)), 10)),
		block15C, block16, field("B20", filingLanguage(employer.Language)),
	)
	record.attrs = []xml.Attr{
		{Name: xml.Name{Local: "PrintingLanguage"}, Value: filingLanguage(employee.Language)}, {Name: xml.Name{Local: "Issue"}, Value: "D"},
	}
	root := element("ROEHEADER", record)
	for _, attr := range []struct{ name, value string }{
		{"FileVersion", "W-2.0"}, {"SoftwareVendor", "LineLedger"}, {"ProductName", "LineLedger"}, {"ProductVersion", truncateText(version, 10)},
	} {
		root.attrs = append(root.attrs, xml.Attr{Name: xml.Name{Local: attr.name}, Value: attr.value})
	}
	return xmlDocument(root)
}

func regionName(code string) string {
	if name, ok := map[string]string{
		"AB": "Alberta", "BC": "British Columbia", "MB": "Manitoba", "NB": "New Brunswick",
		"NL": "Newfoundland and Labrador", "NS": "Nova Scotia", "NT": "Northwest Territories",
		"NU": "Nunavut", "ON": "Ontario", "PE": "Prince Edward Island", "QC": "Quebec",
		"SK": "Saskatchewan", "YT": "Yukon",
	}[code]; ok {
		return name
	}
	return code
}

func roeText(text string, limit int) string {
	var clean strings.Builder
	for _, c := range strings.Join(strings.Fields(text), " ") {
		if roeCharset.MatchString(string(c)) || c == rune(96) {
			clean.WriteRune(c)
			continue
		}
		switch c {
		case '‘', '’':
			clean.WriteByte('\'')
		case '“', '”':
			clean.WriteByte('"')
		case '–', '—':
			clean.WriteByte('-')
		default:
			for _, simplified := range norm.NFKD.String(string(c)) {
				if simplified != c && roeCharset.MatchString(string(simplified)) {
					clean.WriteRune(simplified)
				}
			}
		}
	}
	return truncateText(clean.String(), limit)
}

// BuildROE consumes posted pay snapshots ordered by period end. It fills gaps
// between known periods and includes later payouts in the final worked period.
func BuildROE(frequency, employee, firstDay, lastDay, reason string, lines []ROEPeriod) (ROE, error) {
	r := ROE{Employee: employee, FirstDay: firstDay, LastDay: lastDay, Reason: reason, Periods: []ROEPeriod{}}
	if !roeReason.MatchString(reason) {
		return r, fmt.Errorf("invalid reason for issuing a Record of Employment")
	}
	return buildROEPeriods(r, frequency, lines)
}
