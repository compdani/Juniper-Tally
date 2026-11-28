package payroll

import (
	"math"
	"sort"
	"time"
)

func buildROEPeriods(roe ROE, frequency string, lines []ROEPeriod) (ROE, error) {
	last, err := time.Parse(time.DateOnly, roe.LastDay)
	if err != nil {
		return roe, err
	}
	limit15AC, limit15B := 27, 14
	roe.PayPeriodType = "B"
	switch frequency {
	case "weekly":
		limit15AC, limit15B, roe.PayPeriodType = 53, 27, "W"
	case "semi_monthly":
		limit15AC, limit15B, roe.PayPeriodType = 25, 13, "S"
	case "monthly":
		limit15AC, limit15B, roe.PayPeriodType = 13, 7, "M"
	}
	if len(lines) == 0 {
		return roe, nil
	}
	lines = append([]ROEPeriod(nil), lines...)
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].PeriodEnd > lines[j].PeriodEnd })
	earliest, err := time.Parse(time.DateOnly, lines[len(lines)-1].PeriodEnd)
	if err != nil {
		return roe, err
	}
	end, err := time.Parse(time.DateOnly, lines[0].PeriodEnd)
	if err != nil {
		return roe, err
	}
	if !last.Before(roePeriodStart(frequency, earliest)) {
		for roePeriodStart(frequency, end).After(last) {
			end = roePeriodStart(frequency, end).AddDate(0, 0, -1)
		}
	}
	floor := earliest
	if hire, err := time.Parse(time.DateOnly, roe.FirstDay); err == nil && hire.After(floor) {
		floor = hire
	}
	for i := 0; i < limit15AC && !end.Before(floor); i++ {
		start := roePeriodStart(frequency, end)
		period := ROEPeriod{PeriodEnd: end.Format(time.DateOnly)}
		from := start.Format(time.DateOnly)
		for _, line := range lines {
			if (line.PeriodEnd >= from && line.PeriodEnd <= period.PeriodEnd) || (i == 0 && line.PeriodEnd > period.PeriodEnd) {
				period.InsurableHours += line.InsurableHours
				period.InsurableEarningsCents += line.InsurableEarningsCents
			}
		}
		period.InsurableHours = math.Round(period.InsurableHours*100) / 100
		roe.TotalInsurableHours += period.InsurableHours
		if i < limit15B {
			roe.TotalInsurableEarningsCents += period.InsurableEarningsCents
			roe.Block15BPeriods++
		}
		roe.Periods = append(roe.Periods, period)
		end = start.AddDate(0, 0, -1)
	}
	roe.TotalInsurableHours = math.Round(roe.TotalInsurableHours*100) / 100
	if len(roe.Periods) > 0 {
		roe.FinalPeriodEnd = roe.Periods[0].PeriodEnd
		final, err := time.Parse(time.DateOnly, roe.FinalPeriodEnd)
		if err != nil {
			return roe, err
		}
		monthEnd := final.AddDate(0, 0, 1).Month() != final.Month()
		if frequency == "semi_monthly" && !monthEnd && final.Day() != 15 {
			roe.PayPeriodType = "E"
		}
		if frequency == "monthly" && !monthEnd {
			roe.PayPeriodType = "O"
		}
	}
	return roe, nil
}

func roePeriodStart(frequency string, end time.Time) time.Time {
	switch frequency {
	case "weekly":
		return end.AddDate(0, 0, -6)
	case "monthly":
		return time.Date(end.Year(), end.Month(), 1, 0, 0, 0, 0, time.UTC)
	case "semi_monthly":
		day := 1
		if end.Day() > 15 {
			day = 16
		}
		return time.Date(end.Year(), end.Month(), day, 0, 0, 0, 0, time.UTC)
	default:
		return end.AddDate(0, 0, -13)
	}
}
