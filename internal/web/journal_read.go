package web

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
)

func authorizeAccountingRoute(e *core.RequestEvent, policy *access.Access) (*access.AuthorizedTenant, error) {
	e.Response.Header().Set("Cache-Control", "no-store")
	actor, err := policy.AuthenticateRequest(e.App, e)
	if err != nil {
		return nil, access.ToAPIError(e, err)
	}
	tenant, err := policy.AuthorizeSection(e.App, actor, e.Request.PathValue("slug"), auth.SectionAccounting)
	if err != nil {
		return nil, access.ToAPIError(e, err)
	}
	return tenant, nil
}

type journalSummary struct {
	ID       int64  `json:"id"`
	RecordID string `json:"record_id"`
	EntryNo  string `json:"entry_no"`
	Date     string `json:"date"`
	Memo     string `json:"memo"`
	Revision int64  `json:"revision"`
	Posted   bool   `json:"posted"`
	Voided   bool   `json:"voided"`
}

type journalDetailLine struct {
	ID                 int64        `db:"id" json:"id"`
	AccountID          int64        `db:"account_id" json:"account_id"`
	DebitCents         ledger.Cents `db:"debit_cents" json:"debit_cents"`
	CreditCents        ledger.Cents `db:"credit_cents" json:"credit_cents"`
	Memo               string       `db:"memo" json:"memo"`
	ContactID          int64        `db:"contact_id" json:"contact_id,omitempty"`
	TaxCodeID          int64        `db:"tax_code_id" json:"tax_code_id,omitempty"`
	ClassID            int64        `db:"class_id" json:"class_id,omitempty"`
	LocationID         int64        `db:"location_id" json:"location_id,omitempty"`
	FundID             int64        `db:"fund_id" json:"fund_id,omitempty"`
	CurrencyCode       string       `db:"currency_code" json:"currency_code,omitempty"`
	FXRate             string       `db:"fx_rate" json:"fx_rate,omitempty"`
	ForeignDebitCents  ledger.Cents `db:"foreign_debit_cents" json:"foreign_debit_cents"`
	ForeignCreditCents ledger.Cents `db:"foreign_credit_cents" json:"foreign_credit_cents"`
}

func summarizeJournal(record *core.Record) journalSummary {
	return journalSummary{
		ID:       int64(record.GetFloat("public_id")),
		RecordID: record.Id,
		EntryNo:  record.GetString("entry_no"),
		Date:     record.GetString("entry_date"),
		Memo:     record.GetString("memo"),
		Revision: int64(record.GetFloat("revision")),
		Posted:   record.GetBool("is_posted"),
		Voided:   record.GetString("voided_at") != "",
	}
}

func listJournals(e *core.RequestEvent, policy *access.Access) error {
	tenant, err := authorizeAccountingRoute(e, policy)
	if err != nil {
		return err
	}
	const pageSize = 50
	limit := int64(pageSize)
	if rawLimit := e.Request.URL.Query().Get("limit"); rawLimit != "" {
		limit, err = positivePublicID(rawLimit)
		if err != nil || limit > 100 {
			return e.BadRequestError("The limit must be between 1 and 100.", nil)
		}
	}
	filter := "company = {:company}"
	params := dbx.Params{"company": tenant.Company.Id}
	if rawBefore := e.Request.URL.Query().Get("before"); rawBefore != "" {
		before, err := positivePublicID(rawBefore)
		if err != nil {
			return e.BadRequestError("Use a valid journal ID as the cursor.", nil)
		}
		filter += " && public_id < {:before}"
		params["before"] = before
	}
	records, err := e.App.FindRecordsByFilter("journal_entries", filter, "-public_id", int(limit)+1, 0, params)
	if err != nil {
		return e.InternalServerError("Couldn't load journal entries.", err)
	}
	var nextBefore *int64
	if int64(len(records)) > limit {
		records = records[:limit]
		next := int64(records[len(records)-1].GetFloat("public_id"))
		nextBefore = &next
	}
	items := make([]journalSummary, len(records))
	for i, record := range records {
		items[i] = summarizeJournal(record)
	}
	return e.JSON(http.StatusOK, struct {
		Items      []journalSummary `json:"items"`
		NextBefore *int64           `json:"next_before"`
	}{items, nextBefore})
}

func viewJournal(e *core.RequestEvent, policy *access.Access) error {
	tenant, err := authorizeAccountingRoute(e, policy)
	if err != nil {
		return err
	}
	id, err := positivePublicID(e.Request.PathValue("id"))
	if err != nil {
		return e.NotFoundError("The requested journal wasn't found.", nil)
	}

	// Read header and lines with one SQLite snapshot so an edit cannot expose
	// a header revision paired with lines from a different revision.
	var response struct {
		journalSummary
		Lines []journalDetailLine `json:"lines"`
	}
	err = e.App.RunInTransaction(func(txApp core.App) error {
		if _, err := policy.AuthorizeInTx(txApp, tenant.Principal, tenant.Company.Id, access.CompanyAuthOptions{
			AllSections: []auth.Section{auth.SectionAccounting},
		}); err != nil {
			return access.ToAPIError(e, err)
		}
		header, err := txApp.FindFirstRecordByFilter("journal_entries", "company = {:company} && public_id = {:id}", dbx.Params{
			"company": tenant.Company.Id,
			"id":      id,
		})
		if errors.Is(err, sql.ErrNoRows) {
			return e.NotFoundError("The requested journal wasn't found.", nil)
		}
		if err != nil {
			return e.InternalServerError("Couldn't load the journal entry.", err)
		}
		response.journalSummary = summarizeJournal(header)
		// Always scope the parent, line, and account to the authorized company.
		err = txApp.DB().NewQuery(`
			SELECT line.public_id AS id, account.public_id AS account_id,
			       line.debit_cents, line.credit_cents, line.memo, COALESCE(contact.public_id, 0) AS contact_id,
			       COALESCE(tax.public_id, 0) AS tax_code_id,
			       COALESCE(class.public_id, 0) AS class_id,
			       COALESCE(location.public_id, 0) AS location_id,
			       COALESCE(fund.public_id, 0) AS fund_id,
			       COALESCE(line.currency_code, '') AS currency_code,
			       COALESCE(line.fx_rate, '') AS fx_rate,
			       COALESCE(line.foreign_debit_cents, 0) AS foreign_debit_cents,
			       COALESCE(line.foreign_credit_cents, 0) AS foreign_credit_cents
			FROM journal_lines AS line
			JOIN accounts AS account ON account.id = line.account AND account.company = line.company
			LEFT JOIN contacts AS contact ON contact.id = line.contact AND contact.company = line.company
			LEFT JOIN tax_codes AS tax ON tax.id = line.tax_code AND tax.company = line.company
			LEFT JOIN classifications AS class ON class.id = line.class AND class.company = line.company
			LEFT JOIN locations AS location ON location.id = line.location AND location.company = line.company
			LEFT JOIN funds AS fund ON fund.id = line.fund AND fund.company = line.company
			WHERE line.company = {:company} AND line.journal_entry = {:header}
			ORDER BY line.line_order, line.public_id
		`).Bind(dbx.Params{"company": tenant.Company.Id, "header": header.Id}).WithContext(e.Request.Context()).All(&response.Lines)
		if err != nil {
			return e.InternalServerError("Couldn't load the journal lines.", err)
		}
		if response.Lines == nil {
			response.Lines = []journalDetailLine{}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, response)
}

func positivePublicID(raw string) (int64, error) {
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 1 || value > ledger.MaxSafeCents || strconv.FormatInt(value, 10) != raw {
		return 0, errors.New("expected a positive safe integer")
	}
	return value, nil
}
