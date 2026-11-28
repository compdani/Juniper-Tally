package payroll

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func filingExample() (FilingEmployer, FilingEmployee) {
	employer := FilingEmployer{
		Name: "North & Coast Inc", CRAAccount: "123456789RP0001", RQIdentification: "1234567890", RQFile: "RS0001",
		Language: "fr", ContactName: "Marie Example", PhoneArea: "514", PhoneNumber: "555-0134", PhoneExtension: "31",
		Email: "payroll@example.test", WSDRFApplicable: true,
		Address: FilingAddress{Line1: "200 Main St", City: "Montréal", Province: "QC", Country: "CAN", Postal: "H2X 1Y4"},
	}
	employee := FilingEmployee{
		FirstName: "Anne", LastName: "Québec", SIN: "046454286", Province: "QC", DentalCode: "1",
		Address: FilingAddress{Line1: "100 Main St", City: "Montréal", Province: "QC", Country: "CAN", Postal: "H2X 1Y4"},
	}
	return employer, employee
}

// Mirrors tests/Feature/Payroll/CraSlipXmlTest.php.
func TestT4XMLMatchesCRASchema(t *testing.T) {
	employer, employee := filingExample()
	data, err := T4XML(2026, employer, []FilingSlip{{Employee: employee, Amounts: SlipAmounts{
		Employment: 7588100, QPP: 450000, QPP2: 16200, EI: 88325, IncomeTax: 1098722, Insurable: 6890000, Pensionable: 7588100,
		QPIP: 30050, QPIPInsurable: 7588100, EmployerEI: 123655,
	}, OtherInformation: map[string]int64{
		"20": 125500, "30": 100, "31": 100, "32": 100, "33": 100, "34": 100, "36": 100, "40": 20000,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	validatePayrollXML(t, data, "../../tests/fixtures/cra-xml/1-27-1/T619_T4.xsd")
	for _, fragment := range []string{
		"<empt_incamt>75881.00</empt_incamt>", "<qppe_cntrb_amt>162.00</qppe_cntrb_amt>",
		"<tot_empr_eip_amt>1236.55</tot_empr_eip_amt>", "<tot_rpp_cntrb_amt>1255.00</tot_rpp_cntrb_amt>",
		"<oth_tx_ben_amt>200.00</oth_tx_ben_amt>", "<slp_cnt>2</slp_cnt>",
	} {
		if !bytes.Contains(data, []byte(fragment)) {
			t.Errorf("missing T4 fragment %s", fragment)
		}
	}
	if bytes.Count(data, []byte("<empt_incamt>")) != 1 {
		t.Fatal("extra T4 record repeated the payroll amounts")
	}
}

// Mirrors tests/Feature/Payroll/QuebecSlipsTest.php and Rl1SlipBoxesTest.php.
// The Laravel project has no official Revenu Québec partner XSD.
func TestRL1XMLMatchesLaravelVersionedFixture(t *testing.T) {
	employer, employee := filingExample()
	data, err := RL1XML(2026, employer, []FilingSlip{{Employee: employee, Amounts: SlipAmounts{
		Employment: 7588100, QPP: 450000, QPP2: 16200, EI: 88325, QuebecTax: 834555, Pensionable: 7588100,
		QPIP: 30050, QPIPInsurable: 7588100, EmployerQPP: 450000, EmployerQPP2: 16200, EmployerQPIP: 42085, QHSF: 125204,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	expected, err := os.ReadFile("../../tests/fixtures/revenu-quebec/laravel-rl1-2026.xml")
	if err != nil {
		t.Fatal(err)
	}
	canonical := func(input []byte) string {
		return strings.ReplaceAll(strings.Join(strings.Fields(string(input)), " "), "> <", "><")
	}
	if canonical(data) != canonical(expected) {
		t.Fatalf("RL-1 output differs from the Laravel XML fixture:\n%s", data)
	}
}

// Mirrors tests/Feature/Payroll/RoeXmlTest.php.
func TestROEXMLMatchesServiceCanadaSchema(t *testing.T) {
	employer, employee := filingExample()
	roe, err := BuildROE("weekly", "Anne Québec", "2026-01-03", "2026-01-16", "A",
		[]ROEPeriod{{PeriodEnd: "2026-01-09", InsurableHours: 40, InsurableEarningsCents: 100000},
			{PeriodEnd: "2026-01-23", InsurableHours: 0, InsurableEarningsCents: 20000}})
	if err != nil || roe.FinalPeriodEnd != "2026-01-16" || roe.TotalInsurableEarningsCents != 120000 {
		t.Fatalf("ROE periods: %+v, %v", roe, err)
	}
	data, err := ROEXML(employer, ROEEmployee{FilingEmployee: employee, Occupation: "Accounting", Language: "fr"}, roe, "dev")
	if err != nil {
		t.Fatal(err)
	}
	validatePayrollXML(t, data, "../../tests/fixtures/service-canada/roe-web-payroll-extract-2.0/PayrollExtractXmlV2.xsd")
	if !bytes.Contains(data, []byte("<AMT>200.00</AMT>")) {
		t.Fatal("later payout was not included in the final period")
	}
}

func validatePayrollXML(t *testing.T, data []byte, schema string) {
	t.Helper()
	tool, err := exec.LookPath("xmllint")
	if err != nil {
		t.Skip("xmllint unavailable")
	}
	abspath, err := filepath.Abs(schema)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(tool, "--nonet", "--noout", "--schema", abspath, "-")
	cmd.Stdin = bytes.NewReader(data)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("schema %s: %v\n%s\n%s", schema, err, out, data)
	}
}
