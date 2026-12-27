package bankstatement

import (
	"regexp"
	"strings"
	"time"
)

// DateFormatGuess is the output of GuessDateFormat, mirroring
// App\Services\Banking\Import\Support\DateFormatGuesser::guess().
type DateFormatGuess struct {
	Format    string `json:"format"`
	Ambiguous bool   `json:"ambiguous"`
}

// candidateDateFormats lists the styles GuessDateFormat tries. The first wins a
// tie, so of two numeric orders the more common one comes first. Padding and
// the length of a month name don't matter: ParseDate accepts both.
var candidateDateFormats = []string{
	"Y-m-d", "Y/m/d", "Y.m.d", "Y M d", "Y-M-d",
	"d M Y", "d-M-Y", "d/M/Y", "d M, Y", "M d, Y", "M d Y", "M-d-Y", "M/d/Y",
	"d M y", "d-M-y", "d/M/y", "M d, y", "M d y", "M-d-y",
	"m/d/Y", "d/m/Y", "m-d-Y", "d-m-Y", "d.m.Y", "m.d.Y",
	"m/d/y", "d/m/y", "m-d-y", "d-m-y", "d.m.y", "m.d.y",
	"Ymd",
}

var (
	dateWeekdayPattern = regexp.MustCompile(`(?i)^(?:mon|tue|tues|wed|thu|thur|thurs|fri|sat|sun|monday|tuesday|wednesday|thursday|friday|saturday|sunday)[.,]?\s+`)
	dateTimePattern    = regexp.MustCompile(`(?i)(?:t|,?\s+)\d{1,2}:\d{2}(?::\d{2}(?:\.\d+)?)?\s*(?:[ap]\.?m\.?)?\s*(?:z|[+-]\d{2}:?\d{2}|[a-z]{2,4})?$`)
	dateMonthPattern   = regexp.MustCompile(`(?i)\b(jan|feb|mar|apr|may|jun|jul|aug|sept?|oct|nov|dec)\.|\bsept\b`)
	lenientDateLayouts = []string{
		"2006-01-02",
		"2006/01/02",
		"2006.01.02",
		"2006-1-2",
		"2006/1/2",
		"02 Jan 2006",
		"2 Jan 2006",
		"02-Jan-2006",
		"2-Jan-2006",
		"02 Jan, 2006",
		"2 Jan, 2006",
		"Jan 02, 2006",
		"Jan 2, 2006",
		"Jan 02 2006",
		"Jan 2 2006",
		"02 January 2006",
		"2 January 2006",
		"January 02, 2006",
		"January 2, 2006",
		"January 02 2006",
		"January 2 2006",
		"20060102",
	}
)

// GuessDateFormat infers the PHP date() format string used by a column from its
// raw date strings, and flags US (month-first) vs EU (day-first) ambiguity when
// both orders read the column equally well but give different dates.
func GuessDateFormat(samples []string) DateFormatGuess {
	best, bestHits := "Y-m-d", 0
	hits := make(map[string]int, len(candidateDateFormats))
	for _, format := range candidateDateFormats {
		for _, sample := range samples {
			if _, ok := parseDateAs(cleanDateCell(sample), format); ok {
				hits[format]++
			}
		}
		if hits[format] > bestHits {
			best, bestHits = format, hits[format]
		}
	}

	swapped := swapDayMonth(best)
	if swapped == "" || hits[swapped] != bestHits {
		return DateFormatGuess{Format: best}
	}
	for _, sample := range samples {
		cell := cleanDateCell(sample)
		first, _ := parseDateAs(cell, best)
		second, _ := parseDateAs(cell, swapped)
		if first != second {
			return DateFormatGuess{Format: best, Ambiguous: true}
		}
	}
	return DateFormatGuess{Format: best}
}

// swapDayMonth returns the other reading of a numeric day/month format, or ""
// for a format that can be read only one way.
func swapDayMonth(format string) string {
	if len(format) != 5 || (format[:1] != "m" && format[:1] != "d") || strings.Contains(format, "M") {
		return ""
	}
	return format[2:3] + format[1:2] + format[:1] + format[3:]
}

// ParseDate parses a tabular date cell using the configured PHP date() format
// first (accepting both zero-padded and unpadded day/month values like PHP's
// CarbonImmutable::createFromFormat), then falling back to unambiguous lenient
// layouts. A weekday before the date and a time after it are ignored. Returns
// canonical ISO YYYY-MM-DD.
func ParseDate(value string, phpFormat string) (string, bool) {
	cell := cleanDateCell(value)
	if cell == "" {
		return "", false
	}
	if iso, ok := parseDateAs(cell, phpFormat); ok {
		return iso, true
	}
	for _, layout := range lenientDateLayouts {
		if t, err := time.Parse(layout, cell); err == nil && t.Year() > 0 {
			return t.Format(time.DateOnly), true
		}
	}
	return "", false
}

// cleanDateCell drops the weekday and time around a date, and writes month
// abbreviations the way time.Parse knows them.
func cleanDateCell(value string) string {
	cell := strings.Join(strings.Fields(value), " ")
	cell = dateWeekdayPattern.ReplaceAllString(cell, "")
	cell = dateTimePattern.ReplaceAllString(cell, "")
	return dateMonthPattern.ReplaceAllStringFunc(cell, func(month string) string { return month[:3] })
}

// parseDateAs reads a cleaned cell in one PHP date() format.
func parseDateAs(cell, phpFormat string) (string, bool) {
	formats := []string{phpFormat}
	if strings.Contains(phpFormat, "M") {
		formats = append(formats, strings.ReplaceAll(phpFormat, "M", "F"))
	} else if strings.Contains(phpFormat, "F") {
		formats = append(formats, strings.ReplaceAll(phpFormat, "F", "M"))
	}
	for _, format := range formats {
		for _, flexible := range []bool{false, true} {
			// Without separators the digits have to be padded.
			if flexible && format == "Ymd" {
				continue
			}
			layout, ok := phpFormatToGoLayout(format, flexible)
			if !ok {
				continue
			}
			if t, err := time.Parse(layout, cell); err == nil && t.Year() > 0 {
				return t.Format(time.DateOnly), true
			}
		}
	}
	return "", false
}

// ParseOFXDate parses an OFX/QFX/QBO date string (e.g. "20260105",
// "20260105120000", "20260105120000.000[-5:EST]") into ISO YYYY-MM-DD by
// strictly validating the leading YYYYMMDD calendar date.
func ParseOFXDate(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) < 8 {
		return "", false
	}
	prefix := trimmed[:8]
	for i := 0; i < 8; i++ {
		if prefix[i] < '0' || prefix[i] > '9' {
			return "", false
		}
	}
	t, err := time.Parse("20060102", prefix)
	if err != nil || t.Year() == 0 || t.Format("20060102") != prefix {
		return "", false
	}
	return t.Format(time.DateOnly), true
}

func parseStrictISODate(value string) (time.Time, bool) {
	t, err := time.Parse(time.DateOnly, value)
	if err != nil || t.Year() == 0 || t.Format(time.DateOnly) != value {
		return time.Time{}, false
	}
	return t, true
}

// phpFormatToGoLayout translates PHP date() tokens used in ColumnMapping into a
// Go time.Parse layout. When flexible is true, zero-padded numeric month/day
// tokens ('m', 'd') map to '1'/'2' so unpadded inputs like "1/5/2026" match
// "m/d/Y" the way PHP's CarbonImmutable::createFromFormat does.
func phpFormatToGoLayout(phpFormat string, flexible bool) (string, bool) {
	if phpFormat == "" {
		return "", false
	}
	var b strings.Builder
	b.Grow(len(phpFormat) + 8)
	for i := 0; i < len(phpFormat); i++ {
		ch := phpFormat[i]
		if ch == '\\' && i+1 < len(phpFormat) {
			i++
			b.WriteByte(phpFormat[i])
			continue
		}
		switch ch {
		case 'Y':
			b.WriteString("2006")
		case 'y':
			b.WriteString("06")
		case 'm':
			if flexible {
				b.WriteByte('1')
			} else {
				b.WriteString("01")
			}
		case 'n':
			b.WriteByte('1')
		case 'd':
			if flexible {
				b.WriteByte('2')
			} else {
				b.WriteString("02")
			}
		case 'j':
			b.WriteByte('2')
		case 'M':
			b.WriteString("Jan")
		case 'F':
			b.WriteString("January")
		default:
			b.WriteByte(ch)
		}
	}
	return b.String(), true
}
