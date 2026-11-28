package payroll

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
)

//go:embed reference_cases.json
var referenceCasesJSON []byte

type calculationReference struct {
	ID                                  string
	Province                            string
	Frequency                           string
	PayDate                             string
	GrossPerPeriodCents                 int64
	FederalClaimCents                   int64
	ProvincialClaimCents                int64
	ExpectedCppEmployeeCents            *int64
	ExpectedCpp2EmployeeCents           *int64
	ExpectedEiEmployeeCents             *int64
	ExpectedQppEmployeeCents            *int64
	ExpectedQpipEmployeeCents           *int64
	ExpectedFederalTaxCents             *int64
	ExpectedProvincialTaxCents          *int64
	ExpectedQuebecTaxCents              *int64
	ExpectedQpp2EmployeeCents           *int64
	ExpectedCppEmployerCents            *int64
	ExpectedCpp2EmployerCents           *int64
	ExpectedEiEmployerCents             *int64
	ExpectedQppEmployerCents            *int64
	ExpectedQpp2EmployerCents           *int64
	ExpectedQpipEmployerCents           *int64
	ExpectedTaxablePensionableUsedCents *int64
	ExpectedInsurableUsedCents          *int64
	ExpectedQpipInsurableUsedCents      *int64
	YTD                                 struct {
		PensionableCents   int64
		InsurableCents     int64
		CppEmployeeCents   int64
		Cpp2EmployeeCents  int64
		EiEmployeeCents    int64
		QppEmployeeCents   int64
		Qpp2EmployeeCents  int64
		QpipEmployeeCents  int64
		QpipInsurableCents int64
	}
}

type CalculationVerification struct {
	Cases    int      `json:"cases"`
	Matched  int      `json:"matched"`
	Awaiting int      `json:"awaiting"`
	Failures []string `json:"failures"`
}

func VerifyCalculations() (CalculationVerification, error) {
	var cases []calculationReference
	if err := json.Unmarshal(referenceCasesJSON, &cases); err != nil {
		return CalculationVerification{}, fmt.Errorf("load payroll verification references: %w", err)
	}
	report := CalculationVerification{Cases: len(cases)}
	for _, ref := range cases {
		pension, pension2 := ref.YTD.CppEmployeeCents, ref.YTD.Cpp2EmployeeCents
		if ref.Province == "QC" {
			pension, pension2 = ref.YTD.QppEmployeeCents, ref.YTD.Qpp2EmployeeCents
		}
		got, err := CalculatePeriod(PeriodInput{
			PayDate: ref.PayDate, Province: ref.Province, PayPeriodsPerYear: PayPeriodsForFrequency(ref.Frequency),
			GrossEarningsCents: ref.GrossPerPeriodCents, FederalClaimCents: ref.FederalClaimCents,
			ProvincialClaimCents: ref.ProvincialClaimCents, YTDPensionableCents: ref.YTD.PensionableCents,
			YTDInsurableCents: ref.YTD.InsurableCents, YTDEIEmployeeCents: ref.YTD.EiEmployeeCents,
			YTDCPPEmployeeCents: pension, YTDCPP2EmployeeCents: pension2,
			YTDQPIPEmployeeCents: ref.YTD.QpipEmployeeCents, YTDQPIPInsurableCents: ref.YTD.QpipInsurableCents,
		})
		if err != nil {
			report.Failures = append(report.Failures, fmt.Sprintf("%s: %v", ref.ID, err))
			continue
		}
		for _, check := range []struct {
			name string
			want *int64
			got  int64
		}{
			{"CPP", ref.ExpectedCppEmployeeCents, got.CPPEmployeeCents},
			{"CPP2", ref.ExpectedCpp2EmployeeCents, got.CPP2EmployeeCents},
			{"EI", ref.ExpectedEiEmployeeCents, got.EIEmployeeCents},
			{"QPP", ref.ExpectedQppEmployeeCents, got.QPPEmployeeCents},
			{"QPP2", ref.ExpectedQpp2EmployeeCents, got.QPP2EmployeeCents},
			{"QPIP", ref.ExpectedQpipEmployeeCents, got.QPIPEmployeeCents},
			{"federal tax", ref.ExpectedFederalTaxCents, got.FederalTaxCents},
			{"provincial tax", ref.ExpectedProvincialTaxCents, got.ProvincialTaxCents},
			{"Quebec tax", ref.ExpectedQuebecTaxCents, got.QuebecTaxCents},
			{"employer CPP", ref.ExpectedCppEmployerCents, got.CPPEmployerCents},
			{"employer CPP2", ref.ExpectedCpp2EmployerCents, got.CPP2EmployerCents},
			{"employer EI", ref.ExpectedEiEmployerCents, got.EIEmployerCents},
			{"employer QPP", ref.ExpectedQppEmployerCents, got.QPPEmployerCents},
			{"employer QPP2", ref.ExpectedQpp2EmployerCents, got.QPP2EmployerCents},
			{"employer QPIP", ref.ExpectedQpipEmployerCents, got.QPIPEmployerCents},
			{"pensionable earnings used", ref.ExpectedTaxablePensionableUsedCents, got.PensionableUsedCents},
			{"insurable earnings used", ref.ExpectedInsurableUsedCents, got.InsurableUsedCents},
			{"QPIP insurable earnings used", ref.ExpectedQpipInsurableUsedCents, got.QPIPInsurableUsedCents},
		} {
			switch {
			case check.want == nil:
				report.Awaiting++
			case *check.want == check.got:
				report.Matched++
			default:
				report.Failures = append(report.Failures, fmt.Sprintf("%s %s: expected %d cents, got %d", ref.ID, check.name, *check.want, check.got))
			}
		}
	}
	return report, nil
}

func VerifyConstants() (int, []string, error) {
	tables, err := loadTables()
	if err != nil {
		return 0, nil, err
	}
	periods := make([]string, 0, len(tables.Federal))
	for period := range tables.Federal {
		periods = append(periods, period)
	}
	slices.Sort(periods)
	var checked int
	var failures []string
	for _, period := range periods {
		table := tables.Federal[period]
		check := func(name, rate string, base, published int64) {
			checked++
			parsed, ok := new(big.Rat).SetString(rate)
			if !ok || parsed.Sign() <= 0 || base <= 0 || published <= 0 {
				failures = append(failures, fmt.Sprintf("%s %s: invalid rate, base or published maximum", period, name))
				return
			}
			if calculated := centsTimesRate(base, rate); calculated != published {
				failures = append(failures, fmt.Sprintf("%s %s: expected %d cents, derived %d", period, name, published, calculated))
			}
		}
		check("CPP", table.CPP.Rate, table.CPP.MaxPensionableCents-table.CPP.BasicExemptionCents, table.CPP.MaxContributionCents)
		check("CPP2", table.CPP2.Rate, table.CPP2.UpperCents-table.CPP2.LowerCents, table.CPP2.MaxContributionCents)
		check("EI", table.EI.Rate, table.EI.MaxInsurableCents, table.EI.MaxPremiumCents)

		constants, err := ConstantsFor(period, "QC")
		if err != nil {
			return checked, failures, err
		}
		qc := constants.prov.Quebec
		if qc == nil {
			return checked, failures, fmt.Errorf("no Quebec constants for %s", period)
		}
		check("QPP", qc.QPP.Rate, qc.QPP.MaxPensionableCents-qc.QPP.BasicExemptionCents, qc.QPP.MaxContributionCents)
		check("QPP2", qc.QPP2.Rate, qc.QPP2.UpperCents-qc.QPP2.LowerCents, qc.QPP2.MaxContributionCents)
		check("Québec EI", qc.EI.Rate, table.EI.MaxInsurableCents, qc.EI.MaxPremiumCents)
		check("QPIP", qc.QPIP.EmployeeRate, qc.QPIP.MaxInsurableCents, qc.QPIP.MaxEmployeePremiumCents)
	}
	return checked, failures, nil
}
