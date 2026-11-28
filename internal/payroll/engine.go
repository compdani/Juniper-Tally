// Package payroll implements LineLedger's exact-cent Canadian federal,
// provincial, territorial, and Québec statutory payroll deduction engine
// (CRA T4127 and Revenu Québec TP-1015.F-V).
package payroll

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed constants_data.json
var constantsDataJSON []byte

var (
	// ErrUnsupportedTaxYear is returned when no statutory table covers the pay
	// date (or the pay date falls past December 31 of the latest loaded table).
	ErrUnsupportedTaxYear = errors.New("payroll: no statutory table loaded for pay date")

	// ErrUnsupportedProvince is returned for unknown province/territory codes.
	ErrUnsupportedProvince = errors.New("payroll: unsupported province code")
)

type rawTableFile struct {
	Federal    map[string]federalPeriod         `json:"federal"`
	Provincial map[string]map[string]provPeriod `json:"provincial"`
}

type cppConfig struct {
	Rate                 string `json:"rate"`
	BaseRate             string `json:"base_rate"`
	FirstAdditionalRate  string `json:"first_additional_rate"`
	BasicExemptionCents  int64  `json:"basic_exemption_cents"`
	MaxPensionableCents  int64  `json:"max_pensionable_cents"`
	MaxContributionCents int64  `json:"max_contribution_cents"`
}

type cpp2Config struct {
	Rate                 string `json:"rate"`
	LowerCents           int64  `json:"lower_cents"`
	UpperCents           int64  `json:"upper_cents"`
	MaxContributionCents int64  `json:"max_contribution_cents"`
}

type eiConfig struct {
	Rate              string `json:"rate"`
	MaxInsurableCents int64  `json:"max_insurable_cents"`
	MaxPremiumCents   int64  `json:"max_premium_cents"`
	EmployerFactor    string `json:"employer_factor"`
}

type taxBracket struct {
	UpTo *int64
	Rate string
}

func (b *taxBracket) UnmarshalJSON(data []byte) error {
	var pair [2]json.RawMessage
	if err := json.Unmarshal(data, &pair); err != nil {
		return err
	}
	if string(pair[0]) != "null" {
		var v int64
		if err := json.Unmarshal(pair[0], &v); err != nil {
			return err
		}
		b.UpTo = &v
	}
	return json.Unmarshal(pair[1], &b.Rate)
}

type surtaxBracket struct {
	ThresholdCents int64
	Rate           string
}

func (s *surtaxBracket) UnmarshalJSON(data []byte) error {
	var pair [2]json.RawMessage
	if err := json.Unmarshal(data, &pair); err != nil {
		return err
	}
	if err := json.Unmarshal(pair[0], &s.ThresholdCents); err != nil {
		return err
	}
	return json.Unmarshal(pair[1], &s.Rate)
}

type healthBand struct {
	Upper *int64
	Base  int64
	Rate  string
	Cap   int64
}

func (h *healthBand) UnmarshalJSON(data []byte) error {
	var quad [4]json.RawMessage
	if err := json.Unmarshal(data, &quad); err != nil {
		return err
	}
	if string(quad[0]) != "null" {
		var v int64
		if err := json.Unmarshal(quad[0], &v); err != nil {
			return err
		}
		h.Upper = &v
	}
	if err := json.Unmarshal(quad[1], &h.Base); err != nil {
		return err
	}
	if err := json.Unmarshal(quad[2], &h.Rate); err != nil {
		return err
	}
	return json.Unmarshal(quad[3], &h.Cap)
}

type taxReductionConfig struct {
	BaseCents      int64  `json:"base_cents"`
	ThresholdCents int64  `json:"threshold_cents"`
	Rate           string `json:"rate"`
	CeilingCents   int64  `json:"ceiling_cents"`
}

type federalTaxConfig struct {
	Brackets                 []taxBracket `json:"brackets"`
	LowestRate               string       `json:"lowest_rate"`
	BPAMaxCents              int64        `json:"bpa_max_cents"`
	BPAMinCents              int64        `json:"bpa_min_cents"`
	BPAPhaseoutLowCents      int64        `json:"bpa_phaseout_low_cents"`
	BPAPhaseoutHighCents     int64        `json:"bpa_phaseout_high_cents"`
	CanadaEmploymentMaxCents int64        `json:"canada_employment_max_cents"`
}

type federalPeriod struct {
	CPP  cppConfig        `json:"cpp"`
	CPP2 cpp2Config       `json:"cpp2"`
	EI   eiConfig         `json:"ei"`
	Tax  federalTaxConfig `json:"tax"`
}

type qpipConfig struct {
	EmployeeRate            string `json:"employee_rate"`
	EmployerRate            string `json:"employer_rate"`
	MaxInsurableCents       int64  `json:"max_insurable_cents"`
	MaxEmployeePremiumCents int64  `json:"max_employee_premium_cents"`
}

type quebecEIOverride struct {
	Rate            string `json:"rate"`
	MaxPremiumCents int64  `json:"max_premium_cents"`
}

type quebecBag struct {
	AbatementRate           string           `json:"abatement_rate"`
	WorkerDeductionRate     string           `json:"worker_deduction_rate"`
	WorkerDeductionMaxCents int64            `json:"worker_deduction_max_cents"`
	QPP                     cppConfig        `json:"qpp"`
	QPP2                    cpp2Config       `json:"qpp2"`
	EI                      quebecEIOverride `json:"ei"`
	QPIP                    qpipConfig       `json:"qpip"`
}

type provPeriod struct {
	Brackets             []taxBracket        `json:"brackets"`
	LowestRate           string              `json:"lowest_rate"`
	BPACents             int64               `json:"bpa_cents"`
	BPAMaxCents          int64               `json:"bpa_max_cents"`
	BPAMinCents          int64               `json:"bpa_min_cents"`
	BPAPhaseoutLowCents  int64               `json:"bpa_phaseout_low_cents"`
	BPAPhaseoutHighCents int64               `json:"bpa_phaseout_high_cents"`
	Surtax               []surtaxBracket     `json:"surtax"`
	HealthPremium        []healthBand        `json:"health_premium"`
	TaxReduction         *taxReductionConfig `json:"tax_reduction"`
	Quebec               *quebecBag          `json:"quebec"`
}

var (
	loadOnce  sync.Once
	tables    rawTableFile
	tablesErr error
)

func loadTables() (*rawTableFile, error) {
	loadOnce.Do(func() {
		tablesErr = json.Unmarshal(constantsDataJSON, &tables)
	})
	return &tables, tablesErr
}

// ConstantSet is the immutable resolved federal + provincial constant set for a
// specific (payDate, province).
type ConstantSet struct {
	PayDate            string
	Province           string
	fed                federalPeriod
	prov               provPeriod
	allFedBasicClaims  map[int64]bool
	allProvBasicClaims map[int64]bool
}

// IsQuebec reports whether the constant set uses Revenu Québec rules (QPP/QPIP/QC tax).
func (c *ConstantSet) IsQuebec() bool { return c.Province == "QC" }

func (c *ConstantSet) EmployeeContributionLimits() (pension, pension2, ei, qpip int64) {
	if qc := c.prov.Quebec; c.IsQuebec() && qc != nil {
		return qc.QPP.MaxContributionCents, qc.QPP2.MaxContributionCents, qc.EI.MaxPremiumCents,
			centsTimesRate(qc.QPIP.MaxInsurableCents, qc.QPIP.EmployeeRate)
	}
	return c.fed.CPP.MaxContributionCents, c.fed.CPP2.MaxContributionCents, c.fed.EI.MaxPremiumCents, 0
}

// ConstantsFor resolves the effective statutory table for payDate (YYYY-MM-DD)
// and province (e.g. "ON", "QC", "BC"). Refuses dates before the earliest table
// or past Dec 31 of the latest table year.
func ConstantsFor(payDate, province string) (*ConstantSet, error) {
	tbl, err := loadTables()
	if err != nil {
		return nil, err
	}
	prov := strings.ToUpper(strings.TrimSpace(province))
	provPeriods, ok := tbl.Provincial[prov]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnsupportedProvince, province)
	}
	fedKey, err := selectEffectiveKey(tbl.Federal, payDate)
	if err != nil {
		return nil, err
	}
	provKey, err := selectEffectiveKey(provPeriods, payDate)
	if err != nil {
		return nil, err
	}

	fedClaims := make(map[int64]bool, len(tbl.Federal))
	for _, fp := range tbl.Federal {
		fedClaims[fp.Tax.BPAMaxCents] = true
	}
	provClaims := make(map[int64]bool, len(provPeriods))
	for _, pp := range provPeriods {
		provClaims[pp.BPACents] = true
		if pp.BPAMaxCents > 0 {
			provClaims[pp.BPAMaxCents] = true
		}
	}

	return &ConstantSet{
		PayDate:            payDate,
		Province:           prov,
		fed:                tbl.Federal[fedKey],
		prov:               provPeriods[provKey],
		allFedBasicClaims:  fedClaims,
		allProvBasicClaims: provClaims,
	}, nil
}

func selectEffectiveKey[V any](periods map[string]V, payDate string) (string, error) {
	if len(payDate) < 10 {
		return "", fmt.Errorf("%w: invalid date %q", ErrUnsupportedTaxYear, payDate)
	}
	keys := make([]string, 0, len(periods))
	for k := range periods {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	selected := ""
	for _, k := range keys {
		if k <= payDate {
			selected = k
		}
	}
	if selected == "" {
		return "", fmt.Errorf("%w: %s precedes earliest table", ErrUnsupportedTaxYear, payDate)
	}
	// Never cover dates past Dec 31 of the selected table's year.
	if payDate[:4] != selected[:4] {
		return "", fmt.Errorf("%w: no statutory table loaded for year %s", ErrUnsupportedTaxYear, payDate[:4])
	}
	return selected, nil
}

// PeriodInput describes one employee's pay period earnings and YTD accumulators.
type PeriodInput struct {
	PayDate                  string
	Province                 string
	PayPeriodsPerYear        int
	GrossEarningsCents       int64
	Bases                    *EarningsBases // nil uses gross earnings for all bases
	DeductionsPerPeriodCents int64
	AnnualDeductionsCents    int64
	AdditionalTaxCents       int64
	VoluntaryDeductionsCents int64
	FederalClaimCents        int64 // -1 uses default basic personal amount; 0 = Claim Code 0
	ProvincialClaimCents     int64 // -1 uses default provincial BPA; 0 = Claim Code 0
	YTDPensionableCents      int64
	YTDCPPEmployeeCents      int64
	YTDCPP2EmployeeCents     int64
	YTDEIEmployeeCents       int64
	YTDInsurableCents        int64
	YTDQPIPEmployeeCents     int64
	YTDQPIPInsurableCents    int64
	YTDBonusTaxableCents     int64
	CPPExempt                bool
	EIExempt                 bool
	QPIPExempt               bool
	IncomeTaxExempt          bool
	DateOfBirth              string // optional YYYY-MM-DD
	CPT30ElectionDate        string // optional YYYY-MM-DD
}

type EarningsBases struct {
	PensionableCents   int64
	InsurableCents     int64
	TaxableCents       int64
	QPIPInsurableCents *int64 // nil uses EI insurable earnings
	BonusTaxableCents  int64
}

// DeductionResult holds exact integer-cent employee deductions and employer
// contributions for one pay period.
type DeductionResult struct {
	GrossCents               int64
	CPPEmployeeCents         int64
	CPPEmployerCents         int64
	CPP2EmployeeCents        int64
	CPP2EmployerCents        int64
	QPPEmployeeCents         int64
	QPPEmployerCents         int64
	QPP2EmployeeCents        int64
	QPP2EmployerCents        int64
	EIEmployeeCents          int64
	EIEmployerCents          int64
	QPIPEmployeeCents        int64
	QPIPEmployerCents        int64
	FederalTaxCents          int64
	ProvincialTaxCents       int64
	QuebecTaxCents           int64
	AdditionalTaxCents       int64
	VoluntaryDeductionsCents int64
	TotalEmployeeDedCents    int64
	TotalEmployerContrCents  int64
	NetPayCents              int64
	PensionableUsedCents     int64
	InsurableUsedCents       int64
	QPIPInsurableUsedCents   int64
}

// PayPeriodsForFrequency maps LineLedger pay frequencies to annual periods.
func PayPeriodsForFrequency(freq string) int {
	switch freq {
	case "weekly":
		return 52
	case "biweekly":
		return 26
	case "semi_monthly":
		return 24
	case "monthly":
		return 12
	default:
		return 0
	}
}

// CalculatePeriod computes all statutory deductions (CPP/QPP, CPP2/QPP2, EI,
// QPIP, Federal + Provincial/Québec income tax) for one pay period.
func CalculatePeriod(in PeriodInput) (DeductionResult, error) {
	c, err := ConstantsFor(in.PayDate, in.Province)
	if err != nil {
		return DeductionResult{}, err
	}
	if in.PayPeriodsPerYear <= 0 || in.GrossEarningsCents < 0 {
		return DeductionResult{}, fmt.Errorf("payroll: invalid pay periods or negative gross")
	}
	bases := EarningsBases{
		PensionableCents: in.GrossEarningsCents,
		InsurableCents:   in.GrossEarningsCents,
		TaxableCents:     in.GrossEarningsCents,
	}
	if in.Bases != nil {
		bases = *in.Bases
	}

	cppCfg := c.fed.CPP
	cpp2Cfg := c.fed.CPP2
	eiRate := c.fed.EI.Rate
	eiMaxPrem := c.fed.EI.MaxPremiumCents
	if c.IsQuebec() && c.prov.Quebec != nil {
		cppCfg = c.prov.Quebec.QPP
		cpp2Cfg = c.prov.Quebec.QPP2
		eiRate = c.prov.Quebec.EI.Rate
		eiMaxPrem = c.prov.Quebec.EI.MaxPremiumCents
	}

	// 1. CPP / QPP + CPP2 / QPP2
	var pensionEmp, pension2Emp, basePension, enhancedPension, pensionUsed int64
	if !in.CPPExempt && !pensionAgeExempt(in, c.IsQuebec()) {
		exempPerPeriod := truncateRat(ratDivInt(cppCfg.BasicExemptionCents, int64(in.PayPeriodsPerYear)), 100000000)
		contributory := new(big.Rat).Sub(new(big.Rat).SetInt64(bases.PensionableCents), exempPerPeriod)
		if contributory.Sign() > 0 {
			uncapped := roundRatToCents(ratMulStr(contributory, cppCfg.Rate))
			room := max64(0, cppCfg.MaxContributionCents-in.YTDCPPEmployeeCents)
			pensionEmp = min64(uncapped, room)
			if pensionEmp > 0 {
				ratio := truncateRat(new(big.Rat).Quo(mustRat(cppCfg.BaseRate), mustRat(cppCfg.Rate)), 10000000000)
				basePension = roundRatToCents(new(big.Rat).Mul(new(big.Rat).SetInt64(pensionEmp), ratio))
			}
			firstAdd := pensionEmp - basePension

			cpp2Base := max64(0, min64(in.YTDPensionableCents+bases.PensionableCents, cpp2Cfg.UpperCents)-max64(in.YTDPensionableCents, cpp2Cfg.LowerCents))
			cpp2Uncapped := centsTimesRate(cpp2Base, cpp2Cfg.Rate)
			cpp2Room := max64(0, cpp2Cfg.MaxContributionCents-in.YTDCPP2EmployeeCents)
			pension2Emp = min64(cpp2Uncapped, cpp2Room)

			enhancedPension = firstAdd + pension2Emp
			pensionUsed = max64(0, min64(bases.PensionableCents, cpp2Cfg.UpperCents-in.YTDPensionableCents))
		}
	}

	// 2. EI
	var eiEmp, eiEr, insurableUsed int64
	if !in.EIExempt && bases.InsurableCents > 0 {
		uncapped := centsTimesRate(bases.InsurableCents, eiRate)
		room := max64(0, eiMaxPrem-in.YTDEIEmployeeCents)
		eiEmp = min64(uncapped, room)
		eiEr = centsTimesRate(eiEmp, c.fed.EI.EmployerFactor)
		insurableUsed = max64(0, min64(bases.InsurableCents, c.fed.EI.MaxInsurableCents-in.YTDInsurableCents))
	}

	// 3. QPIP (Québec only)
	var qpipEmp, qpipEr, qpipUsed int64
	if c.IsQuebec() && c.prov.Quebec != nil && !in.QPIPExempt {
		qcfg := c.prov.Quebec.QPIP
		qpipBase := bases.InsurableCents
		if bases.QPIPInsurableCents != nil {
			qpipBase = *bases.QPIPInsurableCents
		}
		qpipUsed = max64(0, min64(qpipBase, qcfg.MaxInsurableCents-in.YTDQPIPInsurableCents))
		if qpipUsed > 0 {
			empUncapped := centsTimesRate(qpipUsed, qcfg.EmployeeRate)
			maxEmp := centsTimesRate(qcfg.MaxInsurableCents, qcfg.EmployeeRate)
			qpipEmp = min64(empUncapped, max64(0, maxEmp-in.YTDQPIPEmployeeCents))
			qpipEr = centsTimesRate(qpipUsed, qcfg.EmployerRate)
		}
	}

	// 4. Income Tax (Federal + Provincial / Québec)
	fedClaim := in.FederalClaimCents
	if fedClaim < 0 {
		fedClaim = c.fed.Tax.BPAMaxCents
	}
	provClaim := in.ProvincialClaimCents
	if provClaim < 0 {
		provClaim = c.prov.BPACents
	}

	p := int64(in.PayPeriodsPerYear)
	baseAnnualMax := centsTimesRate(cppCfg.MaxPensionableCents-cppCfg.BasicExemptionCents, cppCfg.BaseRate)
	annualBaseCpp := min64(p*basePension, baseAnnualMax)
	annualEi := min64(p*eiEmp, eiMaxPrem)
	var annualQpip int64
	if c.IsQuebec() && c.prov.Quebec != nil {
		qcfg := c.prov.Quebec.QPIP
		annualQpip = min64(p*qpipEmp, centsTimesRate(qcfg.MaxInsurableCents, qcfg.EmployeeRate))
	}
	creditBase := annualBaseCpp + annualEi + annualQpip
	bonus := min64(max64(0, bases.BonusTaxableCents), bases.TaxableCents)
	var enhancedBonus int64
	if bases.TaxableCents > 0 {
		enhancedBonus = roundRatToCents(ratDivInt(enhancedPension*bonus, bases.TaxableCents))
	}
	annualRegular := p*(bases.TaxableCents-bonus-in.DeductionsPerPeriodCents-enhancedPension+enhancedBonus) - in.AnnualDeductionsCents

	var fedPeriod, provPeriod int64
	if !in.IncomeTaxExempt {
		fedAnnual, provAnnual := annualIncomeTax(c, max64(0, annualRegular), fedClaim, provClaim, creditBase)
		fedPeriod = roundRatToCents(ratDivInt(fedAnnual, p))
		provPeriod = roundRatToCents(ratDivInt(provAnnual, p))
		if bonus > 0 {
			withYTD := annualRegular + max64(0, in.YTDBonusTaxableCents)
			fedBefore, provBefore := annualIncomeTax(c, max64(0, withYTD), fedClaim, provClaim, creditBase)
			fedAfter, provAfter := annualIncomeTax(c, max64(0, withYTD+bonus-enhancedBonus), fedClaim, provClaim, creditBase)
			fedPeriod += max64(0, fedAfter-fedBefore)
			provPeriod += max64(0, provAfter-provBefore)
		}
	}

	res := DeductionResult{
		GrossCents:               in.GrossEarningsCents,
		EIEmployeeCents:          eiEmp,
		EIEmployerCents:          eiEr,
		QPIPEmployeeCents:        qpipEmp,
		QPIPEmployerCents:        qpipEr,
		FederalTaxCents:          fedPeriod,
		AdditionalTaxCents:       in.AdditionalTaxCents,
		VoluntaryDeductionsCents: in.VoluntaryDeductionsCents,
		PensionableUsedCents:     pensionUsed,
		InsurableUsedCents:       insurableUsed,
		QPIPInsurableUsedCents:   qpipUsed,
	}
	if c.IsQuebec() {
		res.QPPEmployeeCents = pensionEmp
		res.QPPEmployerCents = pensionEmp
		res.QPP2EmployeeCents = pension2Emp
		res.QPP2EmployerCents = pension2Emp
		res.QuebecTaxCents = provPeriod
	} else {
		res.CPPEmployeeCents = pensionEmp
		res.CPPEmployerCents = pensionEmp
		res.CPP2EmployeeCents = pension2Emp
		res.CPP2EmployerCents = pension2Emp
		res.ProvincialTaxCents = provPeriod
	}

	res.TotalEmployeeDedCents = pensionEmp + pension2Emp + eiEmp + qpipEmp + fedPeriod + provPeriod + in.AdditionalTaxCents + in.VoluntaryDeductionsCents
	res.TotalEmployerContrCents = pensionEmp + pension2Emp + eiEr + qpipEr
	res.NetPayCents = in.GrossEarningsCents - res.TotalEmployeeDedCents
	return res, nil
}

func annualIncomeTax(c *ConstantSet, a, fedClaim, provClaim, creditBase int64) (int64, int64) {
	t3 := bracketTax(a, c.fed.Tax.Brackets)
	fedBpa := phaseoutBPA(a, c.fed.Tax.BPAMaxCents, c.fed.Tax.BPAMinCents, c.fed.Tax.BPAPhaseoutLowCents, c.fed.Tax.BPAPhaseoutHighCents)
	tc := totalClaim(fedClaim, fedBpa, c.fed.Tax.BPAMaxCents, c.allFedBasicClaims)
	k1 := centsTimesRate(tc, c.fed.Tax.LowestRate)
	k2 := centsTimesRate(creditBase, c.fed.Tax.LowestRate)
	k4 := centsTimesRate(min64(a, c.fed.Tax.CanadaEmploymentMaxCents), c.fed.Tax.LowestRate)
	fedAnnual := max64(0, t3-k1-k2-k4)
	if c.IsQuebec() && c.prov.Quebec != nil {
		fedAnnual -= centsTimesRate(fedAnnual, c.prov.Quebec.AbatementRate)
	}

	// Provincial / Québec tax
	var provAnnual int64
	if c.IsQuebec() && c.prov.Quebec != nil {
		workerDed := min64(centsTimesRate(a, c.prov.Quebec.WorkerDeductionRate), c.prov.Quebec.WorkerDeductionMaxCents)
		aQc := max64(0, a-workerDed)
		t4 := bracketTax(aQc, c.prov.Brackets)
		qcPersonal := provClaim
		if qcPersonal <= 0 {
			qcPersonal = 0
		} else if c.allProvBasicClaims[qcPersonal] {
			qcPersonal = c.prov.BPACents
		}
		kQc := centsTimesRate(qcPersonal, c.prov.LowestRate)
		provAnnual = max64(0, t4-kQc)
	} else {
		t4 := bracketTax(a, c.prov.Brackets)
		provBpa := c.prov.BPACents
		if c.prov.BPAMaxCents > 0 && c.prov.BPAPhaseoutHighCents > c.prov.BPAPhaseoutLowCents {
			provBpa = phaseoutBPA(a, c.prov.BPAMaxCents, c.prov.BPAMinCents, c.prov.BPAPhaseoutLowCents, c.prov.BPAPhaseoutHighCents)
		}
		tcp := totalClaim(provClaim, provBpa, c.prov.BPACents, c.allProvBasicClaims)
		k1p := centsTimesRate(tcp, c.prov.LowestRate)
		k2p := centsTimesRate(creditBase, c.prov.LowestRate)
		factorS := computeTaxReduction(c.prov.TaxReduction, a, t4)
		provBasic := max64(0, t4-k1p-k2p-factorS)
		surtax := computeSurtax(provBasic, c.prov.Surtax)
		hp := computeHealthPremium(a, c.prov.HealthPremium)
		provAnnual = provBasic + surtax + hp
	}

	return fedAnnual, provAnnual
}

func pensionAgeExempt(in PeriodInput, quebec bool) bool {
	if dob, err := time.Parse(time.DateOnly, in.DateOfBirth); err == nil {
		firstAfterBirthday := func(years int) string {
			birthday := dob.AddDate(years, 0, 0)
			return time.Date(birthday.Year(), birthday.Month()+1, 1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
		}
		firstAfter18, firstAfter70 := firstAfterBirthday(18), firstAfterBirthday(70)
		if in.PayDate < firstAfter18 || (!quebec && in.PayDate >= firstAfter70) {
			return true
		}
	}
	if election, err := time.Parse(time.DateOnly, in.CPT30ElectionDate); err == nil && !quebec {
		effective := time.Date(election.Year(), election.Month()+1, 1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
		return in.PayDate >= effective
	}
	return false
}

func bracketTax(aCents int64, brackets []taxBracket) int64 {
	k := new(big.Rat)
	for i, br := range brackets {
		if br.UpTo == nil || aCents <= *br.UpTo {
			tax := new(big.Rat).Sub(ratMulStr(new(big.Rat).SetInt64(aCents), br.Rate), k)
			return max64(0, roundRatToCents(tax))
		}
		nextRate := mustRat(brackets[i+1].Rate)
		diff := new(big.Rat).Sub(nextRate, mustRat(br.Rate))
		k.Add(k, new(big.Rat).Mul(new(big.Rat).SetInt64(*br.UpTo), diff))
	}
	return 0
}

func phaseoutBPA(aCents, maxCents, minCents, low, high int64) int64 {
	if aCents <= low || high <= low {
		return maxCents
	}
	if aCents >= high {
		return minCents
	}
	frac := truncateRat(ratDivInt(aCents-low, high-low), 10000000000)
	red := roundRatToCents(new(big.Rat).Mul(new(big.Rat).SetInt64(maxCents-minCents), frac))
	return maxCents - red
}

func totalClaim(claimCents, testedBpa, maxBpa int64, knownBasics map[int64]bool) int64 {
	if claimCents <= 0 {
		return 0
	}
	if knownBasics[claimCents] {
		return testedBpa
	}
	if claimCents > maxBpa {
		return testedBpa + (claimCents - maxBpa)
	}
	return claimCents
}

func computeSurtax(basicTax int64, brackets []surtaxBracket) int64 {
	var total int64
	for _, b := range brackets {
		if basicTax > b.ThresholdCents {
			total += centsTimesRate(basicTax-b.ThresholdCents, b.Rate)
		}
	}
	return total
}

func computeTaxReduction(cfg *taxReductionConfig, aCents, basicTax int64) int64 {
	if cfg == nil || aCents > cfg.CeilingCents {
		return 0
	}
	amt := cfg.BaseCents
	if aCents > cfg.ThresholdCents {
		amt -= centsTimesRate(aCents-cfg.ThresholdCents, cfg.Rate)
	}
	return min64(basicTax, max64(0, amt))
}

func computeHealthPremium(aCents int64, bands []healthBand) int64 {
	var lower int64
	for _, b := range bands {
		if b.Upper == nil || aCents <= *b.Upper {
			prem := b.Base + centsTimesRate(aCents-lower, b.Rate)
			return min64(prem, b.Cap)
		}
		lower = *b.Upper
	}
	return 0
}

func mustRat(s string) *big.Rat {
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		panic("payroll: invalid decimal constant " + s)
	}
	return r
}

func ratDivInt(num, den int64) *big.Rat {
	return new(big.Rat).SetFrac(big.NewInt(num), big.NewInt(den))
}

// BCMath truncates division to the scale requested by the Laravel calculator.
func truncateRat(r *big.Rat, scale int64) *big.Rat {
	var scaled big.Int
	scaled.Mul(r.Num(), big.NewInt(scale))
	scaled.Quo(&scaled, r.Denom())
	return new(big.Rat).SetFrac(&scaled, big.NewInt(scale))
}

func ratMulStr(v *big.Rat, rate string) *big.Rat {
	return new(big.Rat).Mul(v, mustRat(rate))
}

func centsTimesRate(cents int64, rate string) int64 {
	if cents == 0 {
		return 0
	}
	return roundRatToCents(ratMulStr(new(big.Rat).SetInt64(cents), rate))
}

// roundRatToCents rounds half away from zero to exact integer cents.
func roundRatToCents(r *big.Rat) int64 {
	denom := r.Denom()
	var q, rem big.Int
	q.QuoRem(r.Num(), denom, &rem)
	rem.Abs(&rem)
	rem.Lsh(&rem, 1)
	if rem.Cmp(denom) >= 0 {
		q.Add(&q, big.NewInt(int64(r.Sign())))
	}
	return q.Int64()
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
