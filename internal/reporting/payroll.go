package reporting

import (
	"context"
	"encoding/json"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/ledger"
)

func PayrollRegister(ctx context.Context, app core.App, tenant *access.AuthorizedTenant, p Parameters) ([]Table, error) {
	var items []struct {
		Name      string       `db:"name"`
		Run       string       `db:"run_no"`
		Date      string       `db:"pay_date"`
		Gross     ledger.Cents `db:"gross"`
		CPP       ledger.Cents `db:"cpp"`
		EI        ledger.Cents `db:"ei"`
		Tax       ledger.Cents `db:"tax"`
		Employer  ledger.Cents `db:"employer"`
		Net       ledger.Cents `db:"net"`
		Recurring string       `db:"recurring"`
		JournalID int64        `db:"journal_id"`
	}
	amount := func(fields ...string) string {
		parts := make([]string, 0, len(fields))
		for _, field := range fields {
			parts = append(parts, "CAST(i."+field+" AS INTEGER)")
		}
		return strings.Join(parts, " + ")
	}
	err := app.DB().NewQuery(`
		SELECT c.display_name AS name, r.pay_run_no AS run_no, r.pay_date,
			CAST(i.gross_cents AS INTEGER) AS gross, CAST(i.net_pay_cents AS INTEGER) AS net,
			` + amount("cpp_cents", "cpp2_cents", "qpp_cents", "qpp2_cents") + ` AS cpp,
			` + amount("ei_cents", "qpip_cents") + ` AS ei,
			` + amount("federal_tax_cents", "provincial_tax_cents", "quebec_tax_cents", "additional_tax_cents") + ` AS tax,
			` + amount("employer_cpp_cents", "employer_cpp2_cents", "employer_ei_cents", "employer_qpp_cents", "employer_qpp2_cents",
		"employer_qpip_cents", "employer_qhsf_cents", "employer_cnesst_cents", "employer_wc_cents") + ` AS employer,
			COALESCE(i.recurring_deductions, '') AS recurring,
			COALESCE(j.public_id, 0) AS journal_id
		FROM pay_run_items i
		JOIN pay_runs r ON r.id = i.pay_run AND r.company = i.company
		JOIN contacts c ON c.id = i.contact AND c.company = i.company
		LEFT JOIN journal_entries j ON j.id = r.journal_entry AND j.company = r.company AND j.is_posted = TRUE
		WHERE i.company = {:company} AND r.status IN ('posted', 'paid') AND r.pay_date BETWEEN {:start} AND {:end}
		ORDER BY r.pay_date, c.display_name, i.public_id`).Bind(dbx.Params{
		"company": tenant.Company.Id, "start": p.Start, "end": p.End,
	}).WithContext(ctx).All(&items)
	if err != nil {
		return nil, err
	}
	table := newTable("register", Column{"name", "Employee", Text}, Column{"run_no", "Pay Run", Text}, Column{"pay_date", "Pay Date", Date},
		Column{"gross_cents", "Gross", Cents}, Column{"cpp_cents", "CPP/QPP", Cents}, Column{"ei_cents", "EI/QPIP", Cents},
		Column{"tax_cents", "Income Tax", Cents}, Column{"deductions_cents", "Other Deductions", Cents},
		Column{"employer_cents", "Employer Contributions", Cents}, Column{"net_cents", "Net", Cents})
	totals := make(map[string]ledger.Cents)
	for _, item := range items {
		deductions, err := registrationDeductions(item.Recurring)
		if err != nil {
			return nil, err
		}
		row := Row{Values: map[string]any{"name": item.Name, "run_no": item.Run, "pay_date": item.Date},
			Drills: renameDrill(documentDrill(tenant.Company.GetString("slug"), item.JournalID), "run_no")}
		for name, amount := range map[string]ledger.Cents{
			"gross_cents": item.Gross, "cpp_cents": item.CPP, "ei_cents": item.EI, "tax_cents": item.Tax,
			"deductions_cents": deductions, "employer_cents": item.Employer, "net_cents": item.Net,
		} {
			totals[name], err = totals[name].Add(amount)
			if err != nil {
				return nil, err
			}
			row.Values[name] = amount
		}
		table.Rows = append(table.Rows, row)
	}
	table.Totals = map[string]any{"line_count": len(items)}
	for _, col := range table.Columns[3:] {
		table.Totals[col.Key] = totals[col.Key]
	}
	return []Table{table}, nil
}

func registrationDeductions(snapshot string) (ledger.Cents, error) {
	if snapshot == "" {
		return 0, nil
	}
	var deductions []ledger.PayrollRecurringAmount
	if err := json.Unmarshal([]byte(snapshot), &deductions); err != nil {
		return 0, err
	}
	var total ledger.Cents
	for _, deduction := range deductions {
		var err error
		total, err = total.Add(deduction.AmountCents)
		if err != nil {
			return 0, err
		}
	}
	return total, nil
}
