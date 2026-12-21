package reporting

import (
	"context"
	"fmt"
	"math/big"
	"slices"
	"sort"
	"strconv"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/ledger"
)

const form1099Unassigned = "unassigned"

var form1099Columns = []Column{
	{ledger.Form1099NEC1, "NEC Box 1", Cents},
	{ledger.Form1099MISC1, "MISC Box 1", Cents},
	{ledger.Form1099MISC2, "MISC Box 2", Cents},
	{ledger.Form1099MISC3, "MISC Box 3", Cents},
	{ledger.Form1099MISC6, "MISC Box 6", Cents},
	{ledger.Form1099MISC10, "MISC Box 10", Cents},
	{form1099Unassigned, "Unassigned", Cents},
}

// IRS Instructions for Forms 1099-MISC and 1099-NEC (Rev. December 2026),
// https://www.irs.gov/instructions/i1099mec. Year 0 is the pre-2026 baseline.
// The instructions and Publication 1099 retain $600 for attorney gross
// proceeds, although an IRS guide page lists $2,000.
var form1099Thresholds = map[string]map[int]ledger.Cents{
	ledger.Form1099NEC1:   {0: 60000, 2026: 200000},
	ledger.Form1099MISC1:  {0: 60000, 2026: 200000},
	ledger.Form1099MISC2:  {0: 1000, 2026: 1000},
	ledger.Form1099MISC3:  {0: 60000, 2026: 200000},
	ledger.Form1099MISC6:  {0: 60000, 2026: 200000},
	ledger.Form1099MISC10: {0: 60000, 2026: 60000},
}

func Form1099Threshold(year int) (cents ledger.Cents, published bool) {
	return form1099BoxThreshold(ledger.Form1099NEC1, year)
}

func form1099BoxThreshold(box string, year int) (ledger.Cents, bool) {
	thresholds := form1099Thresholds[box]
	effective, latest := 0, 0
	for published := range thresholds {
		latest = max(latest, published)
		if published <= year {
			effective = max(effective, published)
		}
	}
	return thresholds[effective], year <= latest
}

func form1099ThresholdSummary(year int, form string) string {
	var summary string
	for _, column := range form1099Columns {
		if column.Key == form1099Unassigned || !form1099IncludesBox(form, column.Key) {
			continue
		}
		amount, _ := form1099BoxThreshold(column.Key, year)
		if summary != "" {
			summary += " · "
		}
		summary += column.Label + " $" + DocumentMoney(int64(amount))
	}
	if _, published := Form1099Threshold(year); !published {
		summary += " (provisional)"
	}
	return summary
}

type Form1099Row struct {
	ID        int64  `db:"contact_id"`
	Name      string `db:"name"`
	TaxNumber string `db:"tax_number"`
	Boxes     map[string]ledger.Cents
	Total     ledger.Cents
	FilesNEC  bool
	FilesMISC bool
}

type form1099PaymentLine struct {
	ContactID     int64        `db:"contact_id"`
	Name          string       `db:"name"`
	TaxNumber     string       `db:"tax_number"`
	Source        string       `db:"source"`
	PaymentID     string       `db:"payment_id"`
	PaymentCents  ledger.Cents `db:"payment_cents"`
	OriginalCents ledger.Cents `db:"original_cents"`
	Application   string       `db:"application"`
	AppliedCents  ledger.Cents `db:"applied_cents"`
	Box           string       `db:"box"`
	Weight        ledger.Cents `db:"weight"`
}

const form1099Vendors = `
	SELECT id, public_id, display_name, tax_number
	FROM contacts
	WHERE company = {:company} AND is_vendor = TRUE AND deleted_at = ''
		AND ({:allVendors} OR track_1099 = TRUE)
`

const form1099PaymentLines = `
	WITH vendors AS (` + form1099Vendors + `), bill_cash AS (
		SELECT p.id, v.public_id AS contact_id, p.amount_cents,
			CASE WHEN p.has_home_amount_cents THEN p.home_amount_cents ELSE p.amount_cents END AS home_cents
		FROM bill_payments p
		JOIN vendors v ON v.id = p.contact
		LEFT JOIN accounts a ON a.id = p.paid_from_account AND a.company = p.company
		LEFT JOIN payment_methods m ON m.id = p.payment_method AND m.company = p.company
		WHERE p.company = {:company} AND p.status = 'posted' AND p.deleted_at = ''
			AND p.payment_type = 'vendor'
			AND p.payment_date BETWEEN {:start} AND {:end}
			AND COALESCE(a.subtype, '') != 'credit_card' AND COALESCE(m.is_card, FALSE) = FALSE
	), payment_lines AS (
		SELECT p.contact_id, 'bill' AS source, p.id AS payment_id, p.home_cents AS payment_cents,
			p.amount_cents AS original_cents, COALESCE(ap.id, '') AS application,
			COALESCE(ap.amount_cents, 0) AS applied_cents, COALESCE(a.form1099_box, '') AS box,
			COALESCE(l.line_subtotal_cents, 0) AS weight, ap.public_id AS application_order,
			l.line_order AS line_order, l.public_id AS line_id
		FROM bill_cash p
		LEFT JOIN bill_payment_applications ap ON ap.bill_payment = p.id AND ap.company = {:company}
		LEFT JOIN bills b ON b.id = ap.bill AND b.company = ap.company AND b.status IN ('posted', 'partial', 'paid') AND b.deleted_at = ''
			AND b.bill_type = 'vendor'
		LEFT JOIN bill_lines l ON l.bill = b.id AND l.company = b.company
		LEFT JOIN items i ON i.id = l.item AND i.company = l.company
		LEFT JOIN companies co ON co.id = l.company
		LEFT JOIN accounts a ON a.company = l.company
			AND a.id = CASE WHEN COALESCE(i.track_inventory, FALSE)
				THEN COALESCE(NULLIF(i.inventory_asset_account, ''), NULLIF(co.default_inventory_asset_account, ''), NULLIF(l.account, ''), i.expense_account)
				ELSE COALESCE(NULLIF(l.account, ''), i.expense_account) END
		UNION ALL
		SELECT v.public_id, 'check', c.id,
			-- A foreign cheque reports the home cents its posting took out of
			-- the bank, not its raw foreign amount.
			COALESCE((SELECT SUM(jl.credit_cents - jl.debit_cents) FROM journal_lines jl
				WHERE jl.company = c.company AND jl.journal_entry = c.journal_entry AND jl.account = c.bank_account
					AND c.journal_entry != ''), c.amount_cents), 0, '', 0,
			COALESCE(a.form1099_box, ''), COALESCE(l.amount_cents, 0), 0, l.line_order, l.public_id
		FROM cheques c
		JOIN vendors v ON v.id = c.payee_contact
		LEFT JOIN accounts funding ON funding.id = c.bank_account AND funding.company = c.company
		LEFT JOIN cheque_lines l ON l.cheque = c.id AND l.company = c.company
		LEFT JOIN accounts a ON a.id = l.account AND a.company = l.company
		WHERE c.company = {:company} AND c.status = 'posted' AND c.deleted_at = ''
			AND c.cheque_date BETWEEN {:start} AND {:end} AND c.credit_memo = '' AND c.refunded_receipt = ''
			AND COALESCE(funding.subtype, '') != 'credit_card'
		UNION ALL
		SELECT v.public_id, 'expense', e.id,
			CASE WHEN e.has_home_amount_cents THEN e.home_amount_cents ELSE e.amount_cents END,
			0, '', 0, COALESCE(a.form1099_box, ''), COALESCE(l.amount_cents, 0), 0, l.line_order, l.public_id
		FROM expenses e
		JOIN vendors v ON v.id = e.payee_contact
		LEFT JOIN accounts funding ON funding.id = e.payment_account AND funding.company = e.company
		LEFT JOIN payment_methods m ON m.id = e.payment_method AND m.company = e.company
		LEFT JOIN expense_lines l ON l.expense = e.id AND l.company = e.company
		LEFT JOIN accounts a ON a.id = l.account AND a.company = l.company
		WHERE e.company = {:company} AND e.status = 'posted' AND e.deleted_at = ''
			AND e.expense_date BETWEEN {:start} AND {:end}
			AND COALESCE(funding.subtype, '') != 'credit_card' AND COALESCE(m.is_card, FALSE) = FALSE
	)
	SELECT v.public_id AS contact_id, v.display_name AS name, v.tax_number,
		COALESCE(p.source, '') AS source, COALESCE(p.payment_id, '') AS payment_id,
		CAST(COALESCE(p.payment_cents, 0) AS INTEGER) AS payment_cents,
		CAST(COALESCE(p.original_cents, 0) AS INTEGER) AS original_cents,
		COALESCE(p.application, '') AS application, CAST(COALESCE(p.applied_cents, 0) AS INTEGER) AS applied_cents,
		COALESCE(p.box, '') AS box, CAST(COALESCE(p.weight, 0) AS INTEGER) AS weight
	FROM vendors v LEFT JOIN payment_lines p ON p.contact_id = v.public_id
	WHERE NOT {:allVendors} OR p.payment_id IS NOT NULL
	ORDER BY v.display_name, v.public_id, p.source, p.payment_id, p.application_order, p.line_order, p.line_id
`

func Form1099Calculator(ctx context.Context, app core.App, company string, start, end time.Time) ([]Form1099Row, error) {
	return form1099Calculator(ctx, app, company, start, end, false, false)
}

func form1099Calculator(ctx context.Context, app core.App, company string, start, end time.Time, allVendors, allAccounts bool) ([]Form1099Row, error) {
	if start.Year() != end.Year() || end.Before(start) {
		return nil, fmt.Errorf("%w: a 1099 period must be within one calendar year", ledger.ErrInvalidDate)
	}
	bind := dbx.Params{"company": company, "start": start.Format(time.DateOnly), "end": end.Format(time.DateOnly), "allVendors": allVendors}
	var lines []form1099PaymentLine
	if err := app.DB().NewQuery(form1099PaymentLines).Bind(bind).WithContext(ctx).All(&lines); err != nil {
		return nil, err
	}
	var rows []Form1099Row
	for len(lines) > 0 {
		first := lines[0]
		if len(rows) == 0 || rows[len(rows)-1].ID != first.ContactID {
			rows = append(rows, Form1099Row{
				ID: first.ContactID, Name: first.Name, TaxNumber: first.TaxNumber,
				Boxes: make(map[string]ledger.Cents, len(form1099Columns)),
			})
		}
		count := 1
		for count < len(lines) && lines[count].ContactID == first.ContactID &&
			lines[count].Source == first.Source && lines[count].PaymentID == first.PaymentID {
			count++
		}
		if first.PaymentID != "" {
			if err := rows[len(rows)-1].addPayment(lines[:count]); err != nil {
				return nil, err
			}
		}
		lines = lines[count:]
	}
	necThreshold, _ := Form1099Threshold(start.Year())
	for i := range rows {
		row := &rows[i]
		necAmount := row.Boxes[ledger.Form1099NEC1]
		if allAccounts {
			necAmount += row.Boxes[form1099Unassigned]
		}
		row.FilesNEC = necAmount >= necThreshold
		for box, amount := range row.Boxes {
			if box == form1099Unassigned || box == ledger.Form1099NEC1 {
				continue
			}
			threshold, _ := form1099BoxThreshold(box, start.Year())
			row.FilesMISC = row.FilesMISC || amount >= threshold
		}
	}
	return rows, nil
}

func (row *Form1099Row) addPayment(lines []form1099PaymentLine) error {
	first := lines[0]
	total, err := row.Total.Add(first.PaymentCents)
	if err != nil {
		return err
	}
	row.Total = total
	if first.Source != "bill" {
		return row.addLines(first.PaymentCents, lines)
	}

	var weights []ledger.Cents
	var billLines [][]form1099PaymentLine
	var applied ledger.Cents
	for len(lines) > 0 && lines[0].Application != "" {
		count := 1
		for count < len(lines) && lines[count].Application == lines[0].Application {
			count++
		}
		amount := lines[0].AppliedCents
		if amount > 0 {
			applied, err = applied.Add(amount)
			if err != nil {
				return err
			}
			billLines = append(billLines, lines[:count])
			weights = append(weights, amount)
		}
		lines = lines[count:]
	}
	// Application weights are in the payment currency. Preserve any cash
	// without a bill application before distributing the home-currency cents.
	weights = append(weights, max(0, first.OriginalCents-applied))
	shares, err := form1099Split(first.PaymentCents, weights)
	if err != nil {
		return err
	}
	if shares == nil {
		return row.addBox(form1099Unassigned, first.PaymentCents)
	}
	for i, lines := range billLines {
		if err := row.addLines(shares[i], lines); err != nil {
			return err
		}
	}
	return row.addBox(form1099Unassigned, shares[len(billLines)])
}

func (row *Form1099Row) addLines(amount ledger.Cents, lines []form1099PaymentLine) error {
	weights := make([]ledger.Cents, len(lines))
	for i, line := range lines {
		weights[i] = line.Weight
	}
	shares, err := form1099Split(amount, weights)
	if err != nil {
		return err
	}
	if shares == nil {
		return row.addBox(form1099Unassigned, amount)
	}
	for i, share := range shares {
		if err := row.addBox(lines[i].Box, share); err != nil {
			return err
		}
	}
	return nil
}

func (row *Form1099Row) addBox(box string, amount ledger.Cents) error {
	if _, ok := form1099Thresholds[box]; !ok {
		box = form1099Unassigned
	}
	total, err := row.Boxes[box].Add(amount)
	if err == nil {
		row.Boxes[box] = total
	}
	return err
}

// form1099Split assigns whole cents by largest remainder. Input order breaks
// ties. Exact integer arithmetic supports large payments and signed line
// amounts. A document without a positive net weight stays Unassigned.
func form1099Split(amount ledger.Cents, weights []ledger.Cents) ([]ledger.Cents, error) {
	var denominator big.Int
	for _, weight := range weights {
		denominator.Add(&denominator, big.NewInt(int64(weight)))
	}
	if denominator.Sign() <= 0 {
		return nil, nil
	}
	shares := make([]ledger.Cents, len(weights))
	remainders := make([]big.Int, len(weights))
	order := make([]int, len(weights))
	unallocated := big.NewInt(int64(amount))
	for i, weight := range weights {
		var quotient big.Int
		quotient.Mul(big.NewInt(int64(amount)), big.NewInt(int64(weight)))
		quotient.DivMod(&quotient, &denominator, &remainders[i])
		if !quotient.IsInt64() {
			return nil, ledger.ErrAmountRange
		}
		shares[i] = ledger.Cents(quotient.Int64())
		unallocated.Sub(unallocated, &quotient)
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return remainders[order[i]].Cmp(&remainders[order[j]]) > 0
	})
	for _, i := range order[:int(unallocated.Int64())] {
		shares[i]++
	}
	return shares, nil
}

func (p *Parameters) normalizeForm1099Filters() error {
	for _, filter := range []struct {
		name    string
		value   *string
		choices []string
	}{
		{"vendors", &p.Vendors, []string{"tracked", "all"}},
		{"accounts", &p.Accounts, []string{"allowed", "all"}},
		{"thresholds", &p.Thresholds, []string{"use", "ignore"}},
		{"form", &p.Form, []string{"all", "nec", "misc"}},
	} {
		if *filter.value == "" {
			*filter.value = filter.choices[0]
		} else if !slices.Contains(filter.choices, *filter.value) {
			return fmt.Errorf("%w: invalid %s", ledger.ErrInvalidCommand, filter.name)
		}
	}
	return nil
}

func form1099IncludesBox(form, box string) bool {
	return form != "misc" && box == ledger.Form1099NEC1 || form != "nec" && box != ledger.Form1099NEC1
}

func Form1099(ctx context.Context, app core.App, tenant *access.AuthorizedTenant, p Parameters) ([]Table, error) {
	if err := p.normalizeForm1099Filters(); err != nil {
		return nil, err
	}
	start := time.Date(p.Year, time.January, 1, 0, 0, 0, 0, time.UTC)
	rows, err := form1099Calculator(ctx, app, tenant.Company.Id, start, start.AddDate(1, 0, -1), p.Vendors == "all", p.Accounts == "all")
	if err != nil {
		return nil, err
	}
	table := newTable("vendors", Column{"name", "Vendor", Text}, Column{"tax_number", "Tax ID", Text})
	for _, column := range form1099Columns {
		if column.Key == form1099Unassigned && p.Accounts == "all" ||
			column.Key != form1099Unassigned && form1099IncludesBox(p.Form, column.Key) {
			table.Columns = append(table.Columns, column)
		}
	}
	boxColumns := table.Columns[2:]
	table.Columns = append(table.Columns, Column{"total_cents", "Total Paid", Cents})
	showNEC, showMISC := p.Form != "misc", p.Form != "nec"
	if showNEC {
		table.Columns = append(table.Columns, Column{"files_1099_nec", "Files 1099-NEC", Boolean})
	}
	if showMISC {
		table.Columns = append(table.Columns, Column{"files_1099_misc", "Files 1099-MISC", Boolean})
	}
	totals := make(map[string]ledger.Cents)
	var hasUnassigned bool
	for _, row := range rows {
		hasUnassigned = hasUnassigned || row.Boxes[form1099Unassigned] != 0
		if p.Thresholds == "use" && !(showNEC && row.FilesNEC || showMISC && row.FilesMISC) {
			continue
		}
		values := map[string]any{
			"contact_id": row.ID, "name": row.Name, "tax_number": nullableText(row.TaxNumber),
		}
		if showNEC {
			values["files_1099_nec"] = row.FilesNEC
		}
		if showMISC {
			values["files_1099_misc"] = row.FilesMISC
		}
		var total ledger.Cents
		var hasAmount bool
		for _, column := range boxColumns {
			amount := row.Boxes[column.Key]
			values[column.Key] = amount
			hasAmount = hasAmount || amount != 0
			total, err = total.Add(amount)
			if err != nil {
				return nil, err
			}
		}
		if p.Vendors == "all" && !hasAmount {
			continue
		}
		values["total_cents"] = total
		totals["total_cents"], err = totals["total_cents"].Add(total)
		if err != nil {
			return nil, err
		}
		for _, column := range boxColumns {
			amount := row.Boxes[column.Key]
			totals[column.Key], err = totals[column.Key].Add(amount)
			if err != nil {
				return nil, err
			}
		}
		table.Rows = append(table.Rows, Row{Values: values, Drills: map[string]Drill{
			"name": companyDrill(tenant.Company.GetString("slug"), "/contacts/"+strconv.FormatInt(row.ID, 10), nil),
		}})
	}
	_, published := Form1099Threshold(p.Year)
	table.Totals = map[string]any{
		"count": len(table.Rows), "threshold_published": published,
		"threshold_summary": form1099ThresholdSummary(p.Year, p.Form), "has_unassigned": hasUnassigned,
	}
	for _, column := range table.Columns {
		if column.Type == Cents {
			table.Totals[column.Key] = totals[column.Key]
		}
	}
	return []Table{table}, nil
}
