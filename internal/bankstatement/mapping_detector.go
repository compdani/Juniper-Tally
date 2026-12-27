package bankstatement

import (
	"math"
	"regexp"
	"slices"
	"strings"
)

var (
	dateSynonyms = []string{
		"date", "transaction date", "posted date", "posting date",
		"date posted", "trans date", "value date", "effective date",
		"transaction date posted",
	}
	descriptionSynonyms = []string{
		"description", "memo", "payee", "details", "narrative",
		"transaction", "name", "particulars", "merchant", "note",
	}
	amountSynonyms = []string{
		"amount", "transaction amount", "value",
		"amount cad", "amount usd", "net amount",
	}
	debitSynonyms = []string{
		"debit", "withdrawal", "withdrawals", "money out", "paid out",
		"payment", "payments", "debit amount", "withdrawal amount",
		"funds out", "outflow",
	}
	creditSynonyms = []string{
		"credit", "deposit", "deposits", "money in", "paid in",
		"credit amount", "deposit amount", "funds in", "inflow",
	}
	balanceSynonyms = []string{
		"balance", "running balance", "balance amount",
		"ledger balance", "account balance",
	}
	checkSynonyms = []string{
		"cheque", "check", "cheque number", "check number",
		"cheque no", "check no", "chq", "serial",
	}

	nonAlnumPattern        = regexp.MustCompile(`[^a-z0-9]+`)
	commaDecimalEndPattern = regexp.MustCompile(`,\d{2}$`)
	euThousandsPattern     = regexp.MustCompile(`^\d{1,3}(?:\.\d{3})*,\d{2}$`)
)

// ColumnMappingDetector deterministically infers a tabular ColumnMapping from
// header synonyms and sampled rows, mirroring
// App\Services\Banking\Import\Mapping\ColumnMappingDetector.
type ColumnMappingDetector struct{}

// DetectionResult bundles the detected mapping with date-ambiguity and
// confidence signals.
type DetectionResult struct {
	Mapping             *ColumnMapping
	Confidence          *float64
	DateFormatAmbiguous bool
}

// Detect inspects headers and sampled rows and returns a DetectionResult.
// Mapping is nil when at least a date column and an amount (or debit/credit)
// column cannot be identified.
func (d ColumnMappingDetector) Detect(headers []string, rows []map[string]string) DetectionResult {
	if len(headers) == 0 {
		return DetectionResult{}
	}

	used := make([]string, 0, 6)
	addUsed := func(col string) {
		if col != "" {
			used = append(used, col)
		}
	}

	isDate := columnHolds(rows, isDateCell)
	isAmount := columnHolds(rows, func(value string) bool {
		for _, separator := range []string{".", ","} {
			if _, ok, err := ParseAmount(value, separator); ok && err == nil {
				return !isDateCell(value)
			}
		}
		return false
	})
	// One column for both sides ("Debit/Credit") is either a signed amount or a
	// DR/CR marker, never one side.
	for _, header := range headers {
		if isTwoSidedHeader(header) {
			addUsed(header)
		}
	}
	twoSided := slices.Clone(used)
	markerCol := detectMarkerColumn(headers, rows)
	addUsed(markerCol)

	dateCol := matchHeader(headers, dateSynonyms, used, isDate)
	if dateCol == "" {
		return DetectionResult{}
	}
	addUsed(dateCol)

	debitCol := matchHeader(headers, debitSynonyms, used, isAmount)
	addUsed(debitCol)

	creditCol := matchHeader(headers, creditSynonyms, used, isAmount)
	addUsed(creditCol)

	amountCol := matchHeader(headers, amountSynonyms, used, isAmount)
	if amountCol == "" && debitCol == "" && creditCol == "" {
		if i := slices.IndexFunc(twoSided, isAmount); i >= 0 {
			amountCol = twoSided[i]
		}
	}
	addUsed(amountCol)

	balanceCol := matchHeader(headers, balanceSynonyms, used, isAmount)
	addUsed(balanceCol)

	checkCol := matchHeader(headers, checkSynonyms, used, nil)
	addUsed(checkCol)

	var descCols []string
	if desc := matchHeader(headers, descriptionSynonyms, used, nil); desc != "" {
		descCols = []string{desc}
	} else {
		descCols = []string{}
	}

	// Every row counts: a single day above 12 settles the order.
	dateGuess := GuessDateFormat(sampleColumn(rows, dateCol, len(rows)))

	// A lone debit column still means money out.
	if debitCol != "" && (creditCol != "" || amountCol == "") {
		mapping := ColumnMapping{
			AmountMode:         AmountModeDebitCredit,
			DateColumn:         dateCol,
			DescriptionColumns: descCols,
			DebitColumn:        debitCol,
			CreditColumn:       creditCol,
			BalanceColumn:      balanceCol,
			CheckNumberColumn:  checkCol,
			DateFormat:         dateGuess.Format,
			DecimalSeparator:   detectDecimalSeparator(rows, []string{debitCol, creditCol}),
		}
		conf := d.Confidence(mapping)
		return DetectionResult{
			Mapping:             &mapping,
			Confidence:          &conf,
			DateFormatAmbiguous: dateGuess.Ambiguous,
		}
	}

	if amountCol == "" {
		amountCol = creditCol
	}
	if amountCol == "" {
		return DetectionResult{}
	}

	decimalSep := detectDecimalSeparator(rows, []string{amountCol})
	if markerCol != "" && slices.ContainsFunc(rows, func(row map[string]string) bool {
		amount, _, _ := ParseAmount(row[amountCol], decimalSep)
		return amount < 0
	}) {
		markerCol = "" // The amounts are already signed.
	}
	flipSign := markerCol == "" && detectFlipSign(rows, dateCol, amountCol, balanceCol, dateGuess.Format, decimalSep)

	mapping := ColumnMapping{
		AmountMode:         AmountModeSingle,
		DateColumn:         dateCol,
		DescriptionColumns: descCols,
		AmountColumn:       amountCol,
		MarkerColumn:       markerCol,
		BalanceColumn:      balanceCol,
		CheckNumberColumn:  checkCol,
		DateFormat:         dateGuess.Format,
		DecimalSeparator:   decimalSep,
		FlipSign:           flipSign,
	}
	conf := d.Confidence(mapping)
	return DetectionResult{
		Mapping:             &mapping,
		Confidence:          &conf,
		DateFormatAmbiguous: dateGuess.Ambiguous,
	}
}

// Confidence returns a 0.0-1.0 heuristic score matching
// ColumnMappingDetector::confidence().
func (d ColumnMappingDetector) Confidence(mapping ColumnMapping) float64 {
	score := 0.0
	if isExactHeader(mapping.DateColumn, dateSynonyms) {
		score += 0.4
	} else {
		score += 0.2
	}

	if mapping.AmountMode == AmountModeDebitCredit {
		if isExactHeader(mapping.DebitColumn, debitSynonyms) {
			score += 0.3
		} else {
			score += 0.15
		}
		if mapping.CreditColumn == "" || isExactHeader(mapping.CreditColumn, creditSynonyms) {
			score += 0.3
		} else {
			score += 0.15
		}
	} else {
		singleSynonyms := make([]string, 0, len(amountSynonyms)+len(creditSynonyms)+len(debitSynonyms))
		singleSynonyms = append(singleSynonyms, amountSynonyms...)
		singleSynonyms = append(singleSynonyms, creditSynonyms...)
		singleSynonyms = append(singleSynonyms, debitSynonyms...)
		if isExactHeader(mapping.AmountColumn, singleSynonyms) {
			score += 0.5
		} else {
			score += 0.25
		}
	}

	rounded := math.Round(score*100) / 100
	if rounded > 1.0 {
		return 1.0
	}
	return rounded
}

// matchHeader finds the column named by one of the synonyms. An exact name wins
// over one that contains the synonym as a word, and that over any substring.
// Inexact names also have to pass holds, when given, on the column's values.
func matchHeader(headers, synonyms, exclude []string, holds func(string) bool) string {
	matches := []func(norm, synonym string) bool{
		func(norm, synonym string) bool { return norm == synonym },
		func(norm, synonym string) bool { return strings.Contains(" "+norm+" ", " "+synonym+" ") },
		strings.Contains,
	}
	for i, match := range matches {
		for _, header := range headers {
			if slices.Contains(exclude, header) {
				continue
			}
			norm := normalizeHeaderLabel(header)
			if slices.ContainsFunc(synonyms, func(synonym string) bool { return match(norm, synonym) }) &&
				(i == 0 || holds == nil || holds(header)) {
				return header
			}
		}
	}
	return ""
}

// columnHolds reports whether at least half of a column's values pass. A column
// without values passes.
func columnHolds(rows []map[string]string, valid func(string) bool) func(string) bool {
	return func(column string) bool {
		values := sampleColumn(rows, column, 25)
		hits := 0
		for _, value := range values {
			if valid(value) {
				hits++
			}
		}
		return hits*2 >= len(values)
	}
}

func isDateCell(value string) bool {
	cell := cleanDateCell(value)
	return slices.ContainsFunc(candidateDateFormats, func(format string) bool {
		_, ok := parseDateAs(cell, format)
		return ok
	})
}

// markerSide reads a DR/CR marker: -1 is money out, 1 is money in and 0 is
// neither.
func markerSide(value string) int64 {
	switch normalizeHeaderLabel(value) {
	case "dr", "d", "debit", "debits", "withdrawal":
		return -1
	case "cr", "c", "credit", "credits", "deposit":
		return 1
	}
	return 0
}

// detectMarkerColumn finds the column whose every value is a DR/CR marker.
// Single letters can mean other things, so they need a header that says so or
// both sides in the column.
func detectMarkerColumn(headers []string, rows []map[string]string) string {
	for _, header := range headers {
		values := sampleColumn(rows, header, len(rows))
		if len(values) == 0 {
			continue
		}
		sides := map[int64]bool{}
		words := true
		for _, value := range values {
			sides[markerSide(value)] = true
			words = words && len(normalizeHeaderLabel(value)) > 1
		}
		if !sides[0] && (words || len(sides) == 2 || isTwoSidedHeader(header)) {
			return header
		}
	}
	return ""
}

func isTwoSidedHeader(header string) bool {
	words := strings.Fields(normalizeHeaderLabel(header))
	has := func(names ...string) bool {
		return slices.ContainsFunc(words, func(word string) bool { return slices.Contains(names, word) })
	}
	return has("debit", "debits", "dr", "withdrawal", "withdrawals") && has("credit", "credits", "cr", "deposit", "deposits")
}

func isExactHeader(header string, synonyms []string) bool {
	if header == "" {
		return false
	}
	return slices.Contains(synonyms, normalizeHeaderLabel(header))
}

func normalizeHeaderLabel(header string) string {
	lower := asciiLower(trimASCII(header))
	collapsed := nonAlnumPattern.ReplaceAllString(lower, " ")
	return strings.TrimSpace(collapsed)
}

func sampleColumn(rows []map[string]string, column string, limit int) []string {
	if column == "" || limit <= 0 {
		return nil
	}
	values := make([]string, 0, limit)
	for _, row := range rows {
		val := strings.TrimSpace(row[column])
		if val != "" {
			values = append(values, val)
			if len(values) >= limit {
				break
			}
		}
	}
	return values
}

// detectDecimalSeparator detects European comma decimals (e.g. "45,50" or
// "1.234,56") vs Anglo dot decimals ("1,234.56").
func detectDecimalSeparator(rows []map[string]string, columns []string) string {
	for _, col := range columns {
		if col == "" {
			continue
		}
		for _, val := range sampleColumn(rows, col, 12) {
			// Strip trailing parens/CR/DR/currency symbols so "(1.234,56)" is recognized too.
			numeric := amountKeepPattern.ReplaceAllString(val, "")
			if commaDecimalEndPattern.MatchString(numeric) {
				if !strings.Contains(numeric, ".") || euThousandsPattern.MatchString(numeric) {
					return ","
				}
			}
		}
	}
	return "."
}

// detectFlipSign verifies a single amount column's sign convention against a
// running-balance column. It handles both chronological (oldest-first) and
// reverse-chronological (newest-first) statement exports.
func detectFlipSign(rows []map[string]string, dateCol, amountCol, balanceCol, dateFormat, decimalSep string) bool {
	if balanceCol == "" {
		return false
	}

	points := make([]balancePoint, 0, len(rows))
	for _, row := range rows {
		amt, amtOK, amtErr := ParseAmount(row[amountCol], decimalSep)
		bal, balOK, balErr := ParseAmount(row[balanceCol], decimalSep)
		if !amtOK || amtErr != nil || !balOK || balErr != nil {
			continue
		}
		dt, _ := ParseDate(row[dateCol], dateFormat)
		points = append(points, balancePoint{date: dt, amount: amt, balance: bal, hasBalance: true})
	}
	if newestFirst(points) {
		slices.Reverse(points)
	}

	asIs := 0
	flipped := 0
	for i := 1; i < len(points); i++ {
		// Oldest first: bal[i] = bal[i-1] + effectiveAmt[i].
		step, amt := points[i].balance-points[i-1].balance, points[i].amount
		if amt == 0 {
			continue
		}
		if step == amt {
			asIs++
		} else if step == -amt {
			flipped++
		}
	}
	return flipped > asIs
}

// balancePoint is one statement row in file order.
type balancePoint struct {
	date       string
	amount     int64
	balance    int64
	hasBalance bool
}

// newestFirst reports whether the rows run from the latest to the oldest. The
// running balance decides, whatever sign the amounts carry: it also works
// within one day and when a few dates are out of order. Dates break a tie.
func newestFirst(points []balancePoint) bool {
	oldestFirstSteps, newestFirstSteps, later, earlier := 0, 0, 0, 0
	for i := 1; i < len(points); i++ {
		previous, current := points[i-1], points[i]
		if previous.date != "" && current.date != "" {
			if current.date > previous.date {
				later++
			} else if current.date < previous.date {
				earlier++
			}
		}
		if !previous.hasBalance || !current.hasBalance {
			continue
		}
		step := absInt64(current.balance - previous.balance)
		if current.amount != 0 && step == absInt64(current.amount) {
			oldestFirstSteps++
		}
		if previous.amount != 0 && step == absInt64(previous.amount) {
			newestFirstSteps++
		}
	}
	if oldestFirstSteps != newestFirstSteps {
		return newestFirstSteps > oldestFirstSteps
	}
	return earlier > later
}
