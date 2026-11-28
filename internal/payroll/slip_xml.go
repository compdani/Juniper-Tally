package payroll

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type FilingAddress struct {
	Line1, Line2, City, Province, Country, Postal string
}

type FilingEmployer struct {
	Name, CRAAccount, RQIdentification, RQFile, Language       string
	ContactName, PhoneArea, PhoneNumber, PhoneExtension, Email string
	RepresentativeID                                           string
	Address                                                    FilingAddress
	WSDRFApplicable                                            bool
	RQTransmitter, RQPreparer, RQSlipType                      string
}

type FilingEmployee struct {
	FirstName, LastName, SIN, Province, DentalCode string
	Address                                        FilingAddress
	CPPExempt, EIExempt, QPIPExempt                bool
}

type SlipAmounts struct {
	Employment          int64 `json:"employment_cents"`
	IndianActEmployment int64 `json:"indian_act_employment_cents"`
	CPP                 int64 `json:"cpp_cents"`
	CPP2                int64 `json:"cpp2_cents"`
	QPP                 int64 `json:"qpp_cents"`
	QPP2                int64 `json:"qpp2_cents"`
	EI                  int64 `json:"ei_cents"`
	IncomeTax           int64 `json:"income_tax_cents"`
	QuebecTax           int64 `json:"quebec_tax_cents"`
	Insurable           int64 `json:"insurable_cents"`
	Pensionable         int64 `json:"pensionable_cents"`
	QPIP                int64 `json:"qpip_cents"`
	QPIPInsurable       int64 `json:"qpip_insurable_cents"`
	EmployerCPP         int64 `json:"employer_cpp_cents"`
	EmployerCPP2        int64 `json:"employer_cpp2_cents"`
	EmployerQPP         int64 `json:"employer_qpp_cents"`
	EmployerQPP2        int64 `json:"employer_qpp2_cents"`
	EmployerEI          int64 `json:"employer_ei_cents"`
	EmployerQPIP        int64 `json:"employer_qpip_cents"`
	QHSF                int64 `json:"qhsf_cents"`
}

type FilingSlip struct {
	Employee         FilingEmployee
	Amounts          SlipAmounts
	OtherInformation map[string]int64
}

type xmlField struct {
	tag      string
	value    string
	children []xmlField
	attrs    []xml.Attr
}

func field(tag, value string) xmlField { return xmlField{tag: tag, value: value} }
func element(tag string, children ...xmlField) xmlField {
	return xmlField{tag: tag, children: children}
}

func (f xmlField) MarshalXML(w *xml.Encoder, _ xml.StartElement) error {
	if f.tag == "" {
		return nil
	}
	start := xml.StartElement{Name: xml.Name{Local: f.tag}, Attr: f.attrs}
	if err := w.EncodeToken(start); err != nil {
		return err
	}
	if f.value != "" {
		if err := w.EncodeToken(xml.CharData(f.value)); err != nil {
			return err
		}
	}
	for _, child := range f.children {
		if err := w.Encode(child); err != nil {
			return err
		}
	}
	return w.EncodeToken(start.End())
}

func xmlDocument(root xmlField) ([]byte, error) {
	var data bytes.Buffer
	data.WriteString(xml.Header)
	w := xml.NewEncoder(&data)
	w.Indent("", "  ")
	if err := w.Encode(root); err != nil {
		return nil, err
	}
	data.WriteByte('\n')
	return data.Bytes(), nil
}

func optionalField(tag, value string) xmlField {
	if value == "" {
		return xmlField{}
	}
	return field(tag, value)
}

func truncateText(text string, limit int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) > limit {
		runes = runes[:limit]
	}
	return strings.TrimSpace(string(runes))
}

func fitCRA(text string, limit int) string {
	text = strings.NewReplacer("’", "'", "‘", "'").Replace(text)
	return truncateText(strings.Join(strings.Fields(text), " "), limit)
}

func amount(cents int64) string {
	if cents < 0 {
		return "-" + amount(-cents)
	}
	return fmt.Sprintf("%d.%02d", cents/100, cents%100)
}

func money(tag string, cents int64) xmlField { return field(tag, amount(cents)) }

func moneyWhenNonzero(tag string, cents int64) xmlField {
	if cents == 0 {
		return xmlField{}
	}
	return money(tag, cents)
}

type slipBox struct {
	code, tag string
	cents     int64
	maximum   int64
	required  bool
}

func t4Boxes(a SlipAmounts, year int) []slipBox {
	boxes := []slipBox{
		{"14", "empt_incamt", a.Employment, 10_000_000_000, true},
		{"16", "cpp_cntrb_amt", a.CPP, 1_000_000, false},
	}
	if year >= 2024 {
		boxes = append(boxes, slipBox{"16A", "cppe_cntrb_amt", a.CPP2, 1_000_000, false})
	}
	boxes = append(boxes, slipBox{"17", "qpp_cntrb_amt", a.QPP, 1_000_000, false})
	if year >= 2024 {
		boxes = append(boxes, slipBox{"17A", "qppe_cntrb_amt", a.QPP2, 1_000_000, false})
	}
	return append(boxes,
		slipBox{"18", "empe_eip_amt", a.EI, 1_000_000, false},
		slipBox{"22", "itx_ddct_amt", a.IncomeTax, 10_000_000_000, false},
		slipBox{"24", "ei_insu_ern_amt", a.Insurable, 10_000_000, true},
		slipBox{"26", "cpp_qpp_ern_amt", a.Pensionable, 1_000_000_000, true},
		slipBox{"55", "prov_pip_amt", a.QPIP, 1_000_000, false},
		slipBox{"56", "prov_insu_ern_amt", a.QPIPInsurable, 100_000_000, false},
	)
}

func craFilingAddress(tag string, a FilingAddress) xmlField {
	if a == (FilingAddress{}) {
		return xmlField{}
	}
	return element(tag,
		optionalField("addr_l1_txt", fitCRA(a.Line1, 30)),
		optionalField("addr_l2_txt", fitCRA(a.Line2, 30)),
		optionalField("cty_nm", fitCRA(a.City, 28)),
		optionalField("prov_cd", truncateText(a.Province, 2)),
		optionalField("cntry_cd", truncateText(a.Country, 3)),
		optionalField("pstl_cd", truncateText(strings.ToUpper(strings.Join(strings.Fields(a.Postal), "")), 10)),
	)
}

func filingContact(employer FilingEmployer, transmitter bool) xmlField {
	length := 22
	email := ""
	if transmitter {
		length = 35
		email = employer.Email
	}
	return element("CNTC",
		optionalField("cntc_nm", fitCRA(employer.ContactName, length)),
		optionalField("cntc_area_cd", employer.PhoneArea),
		optionalField("cntc_phn_nbr", employer.PhoneNumber),
		optionalField("cntc_extn_nbr", employer.PhoneExtension),
		optionalField("cntc_email_area", email),
	)
}

var (
	craPayrollAccountPattern = regexp.MustCompile(`^[0-9]{9}RP[0-9]{4}$`)
	rqIdentificationPattern  = regexp.MustCompile(`^[0-9]{10}$`)
	rqFilePattern            = regexp.MustCompile(`^RS[0-9]{4}$`)
	sinPattern               = regexp.MustCompile(`^[0-9]{9}$`)
)

func T4XML(year int, employer FilingEmployer, slips []FilingSlip) ([]byte, error) {
	if !craPayrollAccountPattern.MatchString(employer.CRAAccount) ||
		strings.HasPrefix(employer.CRAAccount, "000000000") || strings.HasSuffix(employer.CRAAccount, "0000") ||
		employer.ContactName == "" || employer.PhoneArea == "" || employer.PhoneNumber == "" || employer.Email == "" {
		return nil, errors.New("complete the CRA payroll account and contact settings before exporting T4 XML")
	}
	if len(slips) == 0 {
		return nil, errors.New("there is no posted payroll for the tax year")
	}
	var nonce [4]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	account := employer.CRAAccount
	repID := xmlField{}
	if employer.RepresentativeID != "" {
		repID = element("TransmitterRepID", field("RepID", employer.RepresentativeID))
	}
	t619 := element("T619",
		element("TransmitterAccountNumber", field("bn15", account)),
		repID,
		field("sbmt_ref_id", strings.ToUpper(hex.EncodeToString(nonce[:]))),
		field("summ_cnt", "1"),
		field("lang_cd", filingLanguage(employer.Language)),
		element("TransmitterName", field("l1_nm", fitCRA(employer.Name, 35))),
		field("TransmitterCountryCode", "CAN"),
		filingContact(employer, true),
	)
	var total SlipAmounts
	amountBoxTotals := make(map[string]int64)
	t4 := element("T4")
	for _, slip := range slips {
		employee, a := slip.Employee, slip.Amounts
		if a.CPP+a.CPP2 > 0 && a.QPP+a.QPP2 > 0 {
			return nil, errors.New("T4 export cannot combine CPP and QPP on one slip")
		}
		if year >= 2023 && (len(employee.DentalCode) != 1 || !strings.Contains("12345", employee.DentalCode)) {
			return nil, errors.New("choose an employer-offered dental benefits code for every T4 employee")
		}
		sin := employee.SIN
		if sin == "" {
			sin = "000000000"
		}
		if !sinPattern.MatchString(sin) {
			return nil, errors.New("an employee Social Insurance Number is invalid")
		}
		ppip := ""
		if employee.Province == "QC" {
			ppip = boolCode(employee.QPIPExempt)
		}
		amounts := element("T4_AMT")
		for _, box := range t4Boxes(a, year) {
			if box.cents < 0 || box.cents >= box.maximum {
				return nil, fmt.Errorf("T4 box %s exceeds the CRA format", box.code)
			}
			if box.required || box.cents > 0 {
				amounts.children = append(amounts.children, money(box.tag, box.cents))
			}
		}
		other := make(map[string]int64, len(slip.OtherInformation)+1)
		for code, cents := range slip.OtherInformation {
			other[code] = cents
		}
		other["71"] += a.IndianActEmployment
		codes := make([]string, 0, len(other))
		for code, cents := range other {
			if cents != 0 {
				codes = append(codes, code)
			}
		}
		sort.Strings(codes)
		var otherFields []xmlField
		for _, code := range codes {
			cents := other[code]
			if box, ok := t4AmountBoxes[code]; ok {
				if cents < 0 || cents >= box.maximum {
					return nil, fmt.Errorf("T4 box %s exceeds the CRA format", code)
				}
				amounts.children = append(amounts.children, money(box.tag, cents))
				amountBoxTotals[code] += cents
				continue
			}
			spec, ok := t4OtherInformation[code]
			if !ok || (spec.firstYear > 0 && year < spec.firstYear) || (spec.lastYear > 0 && year > spec.lastYear) {
				return nil, fmt.Errorf("T4 code %s is not reportable for %d", code, year)
			}
			if cents < 0 || cents >= 1_000_000_000 {
				return nil, fmt.Errorf("T4 code %s exceeds the CRA format", code)
			}
			otherFields = append(otherFields, money(spec.tag, cents))
		}
		record := element("T4Slip",
			element("EMPE_NM", field("snm", fitCRA(employee.LastName, 20)), optionalField("gvn_nm", fitCRA(employee.FirstName, 12))),
			craFilingAddress("EMPE_ADDR", employee.Address),
			field("sin", sin), field("bn", account),
			field("cpp_qpp_xmpt_cd", boolCode(employee.CPPExempt)),
			field("ei_xmpt_cd", boolCode(employee.EIExempt)),
			optionalField("prov_pip_xmpt_cd", ppip),
			field("rpt_tcd", "O"), field("empt_prov_cd", employee.Province),
			optionalField("empr_dntl_ben_rpt_cd", employee.DentalCode),
		)
		identity := append([]xmlField(nil), record.children...)
		record.children = append(record.children, amounts)
		if len(otherFields) > 0 {
			record.children = append(record.children, element("OTH_INFO", otherFields[:min(6, len(otherFields))]...))
		}
		t4.children = append(t4.children, record)
		for pos := 6; pos < len(otherFields); pos += 6 {
			extra := append([]xmlField(nil), identity...)
			extra = append(extra, element("OTH_INFO", otherFields[pos:min(pos+6, len(otherFields))]...))
			t4.children = append(t4.children, element("T4Slip", extra...))
		}
		total.Add(a)
	}
	totals := element("T4_TAMT", money("tot_empt_incamt", total.Employment), money("tot_empe_cpp_amt", total.CPP))
	if year >= 2024 {
		totals.children = append(totals.children, money("tot_empe_cppe_amt", total.CPP2))
	}
	totals.children = append(totals.children, money("tot_empe_eip_amt", total.EI),
		moneyWhenNonzero("tot_rpp_cntrb_amt", amountBoxTotals["20"]), money("tot_itx_ddct_amt", total.IncomeTax),
		moneyWhenNonzero("tot_padj_amt", amountBoxTotals["52"]), money("tot_empr_cpp_amt", total.EmployerCPP))
	if year >= 2024 {
		totals.children = append(totals.children, money("tot_empr_cppe_amt", total.EmployerCPP2))
	}
	totals.children = append(totals.children, money("tot_empr_eip_amt", total.EmployerEI))
	name := []rune(fitCRA(employer.Name, 100))
	cut := min(30, len(name))
	if len(name) > 30 {
		if space := strings.LastIndex(string(name[:31]), " "); space > 0 {
			cut = len([]rune(string(name[:31])[:space]))
		}
	}
	nameBlock := element("EMPR_NM", field("l1_nm", string(name[:cut])), optionalField("l2_nm", fitCRA(string(name[cut:]), 30)))
	t4.children = append(t4.children, element("T4Summary", field("bn", account), nameBlock,
		craFilingAddress("EMPR_ADDR", employer.Address), filingContact(employer, false),
		field("tx_yr", strconv.Itoa(year)), field("slp_cnt", strconv.Itoa(len(t4.children))), field("rpt_tcd", "O"), totals,
	))
	root := element("Submission", t619, element("Return", t4))
	root.attrs = []xml.Attr{{Name: xml.Name{Local: "xmlns:xsi"}, Value: "http://www.w3.org/2001/XMLSchema-instance"}}
	return xmlDocument(root)
}

func boolCode(enabled bool) string {
	if enabled {
		return "1"
	}
	return "0"
}

func filingLanguage(language string) string {
	if language == "fr" || language == "F" {
		return "F"
	}
	return "E"
}

func (a *SlipAmounts) Add(b SlipAmounts) {
	a.Employment += b.Employment
	a.IndianActEmployment += b.IndianActEmployment
	a.CPP += b.CPP
	a.CPP2 += b.CPP2
	a.QPP += b.QPP
	a.QPP2 += b.QPP2
	a.EI += b.EI
	a.IncomeTax += b.IncomeTax
	a.QuebecTax += b.QuebecTax
	a.Insurable += b.Insurable
	a.Pensionable += b.Pensionable
	a.QPIP += b.QPIP
	a.QPIPInsurable += b.QPIPInsurable
	a.EmployerCPP += b.EmployerCPP
	a.EmployerCPP2 += b.EmployerCPP2
	a.EmployerQPP += b.EmployerQPP
	a.EmployerQPP2 += b.EmployerQPP2
	a.EmployerEI += b.EmployerEI
	a.EmployerQPIP += b.EmployerQPIP
	a.QHSF += b.QHSF
}

func RL1XML(year int, employer FilingEmployer, slips []FilingSlip) ([]byte, error) {
	if !rqIdentificationPattern.MatchString(employer.RQIdentification) || !rqFilePattern.MatchString(employer.RQFile) {
		return nil, errors.New("set the Revenu Québec identification and source deductions file numbers")
	}
	taxYear := strconv.Itoa(year)
	count := strconv.Itoa(len(slips))
	transmitter, preparer, slipType := employer.RQTransmitter, employer.RQPreparer, employer.RQSlipType
	if transmitter == "" {
		transmitter = "NP000000"
	}
	if preparer == "" {
		preparer = "NP000000"
	}
	if slipType == "" {
		slipType = "R"
	}
	province := employer.Address.Province
	if province == "" {
		province = "QC"
	}
	name := truncateText(employer.Name, 30)
	header := element("Transmetteur", field("NoIdentification", transmitter), field("NoPreparateur", preparer),
		field("TypeReleve", slipType), field("AnneeImposition", taxYear), field("NbReleves", count),
		element("Nom", field("Ligne1", name)),
		element("Adresse", field("Ligne1", truncateText(employer.Address.Line1, 30)), field("Ville", truncateText(employer.Address.City, 28)),
			field("Province", province), field("CodePostal", strings.ToUpper(strings.Join(strings.Fields(employer.Address.Postal), "")))),
	)
	list := element("RELEVES1")
	var total SlipAmounts
	for i, slip := range slips {
		a := slip.Amounts
		sin := slip.Employee.SIN
		if sin == "" {
			sin = "000000000"
		}
		list.children = append(list.children, element("Releve1",
			field("NoReleve", fmt.Sprintf("%09d", i+1)), field("TypeReleve", slipType), field("AnneeImposition", taxYear),
			field("NoIdentificationQc", employer.RQIdentification), field("NoDossier", employer.RQFile),
			element("NomParticulier", field("NomFamille", truncateText(slip.Employee.LastName, 30)), field("Prenom", truncateText(slip.Employee.FirstName, 30))),
			field("NoAssuranceSociale", sin),
			element("Montants", money("CaseA", a.Employment), moneyWhenNonzero("CaseBA", a.QPP), moneyWhenNonzero("CaseBB", a.QPP2),
				moneyWhenNonzero("CaseC", a.EI), moneyWhenNonzero("CaseE", a.QuebecTax), money("CaseG", a.Pensionable),
				moneyWhenNonzero("CaseH", a.QPIP), money("CaseI", a.QPIPInsurable)),
		))
		total.Add(a)
	}
	applicable := "N"
	var levy int64
	if employer.WSDRFApplicable {
		applicable = "O"
		levy = (total.Employment + 50) / 100
	}
	list.children = append(list.children, element("Sommaire1", field("NoIdentificationQc", employer.RQIdentification),
		field("NoDossier", employer.RQFile), field("AnneeImposition", taxYear), field("NbReleves", count),
		element("NomEmployeur", field("Ligne1", name)),
		element("MontantsTotaux", money("TotalCaseA", total.Employment), money("TotalCaseBA", total.QPP), money("TotalCaseBB", total.QPP2),
			money("TotalCaseC", total.EI), money("TotalCaseE", total.QuebecTax), money("TotalCaseG", total.Pensionable),
			money("TotalCaseH", total.QPIP), money("TotalCaseI", total.QPIPInsurable), money("CotisationEmployeurRRQ", total.EmployerQPP),
			money("CotisationEmployeurRRQSupplementaire", total.EmployerQPP2), money("CotisationEmployeurRQAP", total.EmployerQPIP),
			money("CotisationFSS", total.QHSF)),
		element("FormationMainDoeuvre", field("Assujetti", applicable), money("MasseSalariale", total.Employment),
			money("DepensesFormation", 0), money("CotisationDue", levy)),
	))
	return xmlDocument(element("Transmission", header, list))
}
