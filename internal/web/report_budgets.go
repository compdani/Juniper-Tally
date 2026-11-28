package web

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
)

type budgetRecord struct {
	ID         int64        `json:"id,omitempty"`
	Name       string       `json:"name"`
	FiscalYear int          `json:"fiscal_year"`
	Notes      string       `json:"notes,omitempty"`
	Lines      []budgetLine `json:"lines"`
}

type budgetLine struct {
	Account int64          `json:"account"`
	Months  []ledger.Cents `json:"months"`
}

func registerBudgetRoutes(r *router.Router[*core.RequestEvent], policy *access.Access, companyBase string) {
	path := companyBase + "/budgets"
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		r.Route(method, path, budgetHandler(policy))
	}
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		r.Route(method, path+"/{budget}", budgetHandler(policy))
	}
}

func budgetHandler(policy *access.Access) func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionReports)
		if err != nil {
			return err
		}
		method := e.Request.Method
		var input budgetRecord
		if method == http.MethodPost || method == http.MethodPut {
			if err := decodeStrictJSON(e, &input); err != nil {
				return err
			}
			input.Name = strings.TrimSpace(input.Name)
			if input.ID != 0 || input.Name == "" || utf8RuneCount(input.Name) > 255 ||
				input.FiscalYear < 1 || input.FiscalYear > 9998 || len(input.Lines) > 2000 {
				return e.BadRequestError("Submit a valid budget name, fiscal year and lines.", nil)
			}
		}
		status := http.StatusOK
		var result any
		err = e.App.RunInTransaction(func(tx core.App) error {
			tenant, err := policy.AuthorizeInTx(tx, tenant.Principal, tenant.Company.Id, access.CompanyAuthOptions{
				AllowedAudiences: []access.ActorKind{access.ActorStaff}, AllSections: []auth.Section{auth.SectionReports},
			})
			if err != nil {
				return err
			}
			id := e.Request.PathValue("budget")
			bind := dbx.Params{"company": tenant.Company.Id}
			filter := "company = {:company} && deleted_at = ''"
			if id == "" && method == http.MethodGet {
				records, err := tx.FindRecordsByFilter("budgets", filter, "-fiscal_year,name,public_id", 0, 0, bind)
				if err != nil {
					return err
				}
				items := make([]budgetRecord, 0, len(records))
				for _, record := range records {
					items = append(items, projectBudget(record, nil))
				}
				result = map[string]any{"items": items}
				return nil
			}
			var record *core.Record
			if method == http.MethodPost {
				col, err := tx.FindCachedCollectionByNameOrId("budgets")
				if err != nil {
					return err
				}
				publicID, err := ledger.NextSequence(tx, "public:budgets")
				if err != nil {
					return err
				}
				record = core.NewRecord(col)
				record.Set("company", tenant.Company.Id)
				record.Set("public_id", publicID)
				status = http.StatusCreated
			} else {
				publicID, err := positivePublicID(id)
				if err != nil {
					return ledger.ErrDocumentNotFound
				}
				bind["id"] = publicID
				record, err = tx.FindFirstRecordByFilter("budgets", filter+" && public_id = {:id}", bind)
				if errors.Is(err, sql.ErrNoRows) {
					return ledger.ErrDocumentNotFound
				}
				if err != nil {
					return err
				}
			}
			switch method {
			case http.MethodGet:
				lines, err := getBudgetLines(tx, tenant.Company.Id, record.Id)
				if err != nil {
					return err
				}
				result = projectBudget(record, lines)
			case http.MethodDelete:
				status = http.StatusNoContent
				record.Set("deleted_at", time.Now().UTC())
				return tx.Save(record)
			default:
				if err := replaceBudget(tx, tenant.Company.Id, record, input); err != nil {
					return err
				}
				result = projectBudget(record, input.Lines)
			}
			return nil
		})
		if err != nil {
			return documentAPIError(e, err)
		}
		if status == http.StatusNoContent {
			return e.NoContent(status)
		}
		return e.JSON(status, result)
	}
}

func projectBudget(record *core.Record, lines []budgetLine) budgetRecord {
	return budgetRecord{ID: record.GetInt64("public_id"), Name: record.GetString("name"), FiscalYear: record.GetInt("fiscal_year"),
		Notes: record.GetString("notes"), Lines: lines}
}

func getBudgetLines(app core.App, company, budget string) ([]budgetLine, error) {
	rows, err := app.FindRecordsByFilter("budget_lines", "budget = {:budget} && account.company = {:company}",
		"line_order,id", 0, 0, dbx.Params{"budget": budget, "company": company})
	if err != nil {
		return nil, err
	}
	lines := make([]budgetLine, 0, len(rows))
	for _, row := range rows {
		account, err := app.FindRecordById("accounts", row.GetString("account"))
		if err != nil {
			return nil, err
		}
		months := make([]ledger.Cents, 12)
		for i := range months {
			months[i] = ledger.Cents(row.GetInt64(fmt.Sprintf("month_%d_cents", i+1)))
		}
		lines = append(lines, budgetLine{Account: account.GetInt64("public_id"), Months: months})
	}
	return lines, nil
}

func replaceBudget(app core.App, company string, record *core.Record, input budgetRecord) error {
	record.Set("name", input.Name)
	record.Set("fiscal_year", input.FiscalYear)
	record.Set("notes", input.Notes)
	if err := app.Save(record); err != nil {
		return err
	}
	old, err := app.FindRecordsByFilter("budget_lines", "budget = {:budget}", "", 0, 0, dbx.Params{"budget": record.Id})
	if err != nil {
		return err
	}
	for _, line := range old {
		if err := app.Delete(line); err != nil {
			return err
		}
	}
	col, err := app.FindCachedCollectionByNameOrId("budget_lines")
	if err != nil {
		return err
	}
	seen := make(map[int64]bool, len(input.Lines))
	for i, line := range input.Lines {
		if seen[line.Account] || len(line.Months) != 12 {
			return ledger.ErrInvalidDocument
		}
		seen[line.Account] = true
		account, err := app.FindFirstRecordByFilter("accounts",
			"company = {:company} && public_id = {:account} && deleted_at = '' && (type = 'income' || type = 'expense')",
			dbx.Params{"company": company, "account": line.Account})
		if errors.Is(err, sql.ErrNoRows) {
			return ledger.ErrInvalidDocument
		}
		if err != nil {
			return err
		}
		row := core.NewRecord(col)
		row.Set("budget", record.Id)
		row.Set("account", account.Id)
		row.Set("line_order", i)
		for month, amount := range line.Months {
			value, err := ledger.NewCents(int64(amount))
			if err != nil {
				return err
			}
			row.Set(fmt.Sprintf("month_%d_cents", month+1), value)
		}
		if err := app.Save(row); err != nil {
			return err
		}
	}
	return nil
}
