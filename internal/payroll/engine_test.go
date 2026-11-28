package payroll_test

import (
	"errors"
	"testing"

	"github.com/compdani/lineledger/internal/payroll"
)

func TestCalculatePeriodOntarioAndQuebecAndCaps(t *testing.T) {
	// 1. Ontario biweekly salaried ($3,000 gross / $78,000 annualized) in 2026.
	onRes, err := payroll.CalculatePeriod(payroll.PeriodInput{
		PayDate:              "2026-02-15",
		Province:             "ON",
		PayPeriodsPerYear:    26,
		GrossEarningsCents:   300000,
		FederalClaimCents:    -1,
		ProvincialClaimCents: -1,
	})
	if err != nil {
		t.Fatalf("ON calculate: %v", err)
	}
	if onRes.CPPEmployeeCents <= 0 || onRes.CPPEmployeeCents != onRes.CPPEmployerCents {
		t.Fatalf("ON CPP invalid: %+v", onRes)
	}
	if onRes.QPPEmployeeCents != 0 || onRes.QPIPEmployeeCents != 0 || onRes.QuebecTaxCents != 0 {
		t.Fatalf("ON must not withhold Quebec deductions: %+v", onRes)
	}
	if onRes.EIEmployeeCents != 4890 || onRes.EIEmployerCents != 6846 { // 3000 * 1.63% = 48.90; * 1.4 = 68.46
		t.Fatalf("ON EI = (%d, %d), want (4890, 6846)", onRes.EIEmployeeCents, onRes.EIEmployerCents)
	}
	if onRes.FederalTaxCents <= 0 || onRes.ProvincialTaxCents <= 0 || onRes.NetPayCents >= onRes.GrossCents {
		t.Fatalf("ON taxes/net invalid: %+v", onRes)
	}

	// 2. Quebec biweekly salaried ($3,000 gross) in 2026: QPP, reduced EI (1.30%), QPIP, QC tax, 16.5% fed abatement.
	qcRes, err := payroll.CalculatePeriod(payroll.PeriodInput{
		PayDate:              "2026-02-15",
		Province:             "QC",
		PayPeriodsPerYear:    26,
		GrossEarningsCents:   300000,
		FederalClaimCents:    -1,
		ProvincialClaimCents: -1,
	})
	if err != nil {
		t.Fatalf("QC calculate: %v", err)
	}
	if qcRes.CPPEmployeeCents != 0 || qcRes.ProvincialTaxCents != 0 {
		t.Fatalf("QC must route pension/tax to QPP/Quebec fields: %+v", qcRes)
	}
	if qcRes.QPPEmployeeCents <= 0 || qcRes.QPIPEmployeeCents != 1290 || qcRes.QPIPEmployerCents != 1806 {
		t.Fatalf("QC QPP/QPIP = (qpp=%d, qpip_emp=%d, qpip_er=%d)", qcRes.QPPEmployeeCents, qcRes.QPIPEmployeeCents, qcRes.QPIPEmployerCents)
	}
	if qcRes.EIEmployeeCents != 3900 { // 3000 * 1.30% = 39.00
		t.Fatalf("QC reduced EI = %d, want 3900", qcRes.EIEmployeeCents)
	}
	if qcRes.FederalTaxCents >= onRes.FederalTaxCents || qcRes.QuebecTaxCents <= 0 {
		t.Fatalf("QC federal tax (%d) must be lower than ON (%d) due to 16.5%% abatement, and QC tax (%d) > 0",
			qcRes.FederalTaxCents, onRes.FederalTaxCents, qcRes.QuebecTaxCents)
	}

	// 3. YTD annual cap enforcement: employee already at 2026 CPP max ($4,230.45) and EI max ($1,123.07) pays $0 CPP/EI,
	// while earnings in (YMPE $74,600, YAMPE $85,000] trigger CPP2 at 4%.
	capRes, err := payroll.CalculatePeriod(payroll.PeriodInput{
		PayDate:              "2026-11-15",
		Province:             "ON",
		PayPeriodsPerYear:    26,
		GrossEarningsCents:   400000,
		FederalClaimCents:    -1,
		ProvincialClaimCents: -1,
		YTDPensionableCents:  7460000,
		YTDCPPEmployeeCents:  423045,
		YTDEIEmployeeCents:   112307,
		YTDInsurableCents:    6890000,
	})
	if err != nil {
		t.Fatalf("YTD cap calculate: %v", err)
	}
	if capRes.CPPEmployeeCents != 0 || capRes.EIEmployeeCents != 0 {
		t.Fatalf("capped CPP/EI must be 0, got %+v", capRes)
	}
	if capRes.CPP2EmployeeCents != 16000 || capRes.CPP2EmployerCents != 16000 { // 4000 * 4% = 160.00
		t.Fatalf("CPP2 = (%d, %d), want (16000, 16000)", capRes.CPP2EmployeeCents, capRes.CPP2EmployerCents)
	}

	// 4. British Columbia low-income Factor S tax reduction reduces provincial tax cleanly.
	bcLow, err := payroll.CalculatePeriod(payroll.PeriodInput{
		PayDate:              "2026-02-15",
		Province:             "BC",
		PayPeriodsPerYear:    26,
		GrossEarningsCents:   95000, // ~$24,700 annualized, below BC reduction threshold
		FederalClaimCents:    -1,
		ProvincialClaimCents: -1,
	})
	if err != nil {
		t.Fatalf("BC low-income calculate: %v", err)
	}
	if bcLow.ProvincialTaxCents != 0 {
		t.Fatalf("BC low-income provincial tax = %d, want 0 after Factor S reduction", bcLow.ProvincialTaxCents)
	}

	// 5. Status-Indian / treaty income-tax exemption zeroes federal & provincial tax while keeping CPP/EI.
	exempt, err := payroll.CalculatePeriod(payroll.PeriodInput{
		PayDate:              "2026-02-15",
		Province:             "ON",
		PayPeriodsPerYear:    26,
		GrossEarningsCents:   300000,
		FederalClaimCents:    -1,
		ProvincialClaimCents: -1,
		IncomeTaxExempt:      true,
	})
	if err != nil {
		t.Fatalf("exempt calculate: %v", err)
	}
	if exempt.FederalTaxCents != 0 || exempt.ProvincialTaxCents != 0 || exempt.CPPEmployeeCents <= 0 || exempt.EIEmployeeCents <= 0 {
		t.Fatalf("exempt result invalid: %+v", exempt)
	}

	// 6. Unloaded tax year (2027) is rejected fail-closed.
	if _, err := payroll.CalculatePeriod(payroll.PeriodInput{
		PayDate:            "2027-01-15",
		Province:           "ON",
		PayPeriodsPerYear:  26,
		GrossEarningsCents: 200000,
	}); !errors.Is(err, payroll.ErrUnsupportedTaxYear) {
		t.Fatalf("expected ErrUnsupportedTaxYear for 2027, got %v", err)
	}
}

// Mirrors tests/Feature/Payroll/PayrollVerificationTest.php using a fixture
// exported from the Laravel deduction engine.
func TestLaravelPayrollCalculationReferences(t *testing.T) {
	report, err := payroll.VerifyCalculations()
	if err != nil {
		t.Fatal(err)
	}
	if report.Cases != 117 || report.Matched != 2106 || report.Awaiting != 0 || len(report.Failures) != 0 {
		t.Fatalf("payroll references: %+v", report)
	}
	t.Logf("%d cases, %d matched amounts, %d components awaiting references", report.Cases, report.Matched, report.Awaiting)
}

func TestLoadedPayrollConstants(t *testing.T) {
	checked, failures, err := payroll.VerifyConstants()
	if err != nil || checked == 0 || len(failures) != 0 {
		t.Fatalf("payroll constants: checked=%d failures=%v error=%v", checked, failures, err)
	}
	t.Logf("%d contribution maxima verified", checked)
}
