package ledger

import (
	"context"
	"fmt"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/jobs"
)

// PayStatementOutboxKind emails one employee one pay statement.
const PayStatementOutboxKind = "payroll.pay_statement"

// PayStatementMail names the pay run line whose statement is sent. The address,
// the figures and whether the run still stands are all read when it is sent.
type PayStatementMail struct {
	ItemID int64 `json:"item_id"`
}

// EmailPayStatementsInput picks the lines to send. None means the whole run.
type EmailPayStatementsInput struct {
	ItemIDs []int64 `json:"item_ids"`
}

type EmailPayStatementsResult struct {
	Queued int `json:"queued"`
	// NoEmail lists the employees who have no usable email address.
	NoEmail []string `json:"no_email"`
}

// EmailPayStatements queues the pay statements of a posted run to its employees.
func (s *Service) EmailPayStatements(ctx context.Context, actor *access.Principal, companyID string, payRunPublicID int64, input EmailPayStatementsInput) (EmailPayStatementsResult, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return EmailPayStatementsResult{}, access.ErrInvalidActor
	}
	var out EmailPayStatementsResult
	err := s.runV1Tx(ctx, func(tx core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(tx, actor, companyID, payrollAuthOptions)
		if err != nil {
			return err
		}
		run, err := findCompanyRecordByPublicID(tx, CollectionPayRuns, tenant.Company.Id, payRunPublicID)
		if err != nil {
			return err
		}
		if status := run.GetString("status"); status != "posted" && status != "paid" {
			return fmt.Errorf("%w: Post the pay run before emailing its pay statements.", ErrDocumentConflict)
		}
		if !tx.Settings().SMTP.Enabled {
			return fmt.Errorf("%w: Outgoing email isn't set up on this server, so pay statements can't be sent.", ErrInvalidDocument)
		}
		items, err := payrollRunItems(tx, run)
		if err != nil {
			return err
		}
		if len(input.ItemIDs) > 0 {
			chosen := slices.DeleteFunc(slices.Clone(items), func(item *core.Record) bool {
				return !slices.Contains(input.ItemIDs, item.GetInt64("public_id"))
			})
			if len(chosen) != len(slices.Compact(slices.Sorted(slices.Values(input.ItemIDs)))) {
				return fmt.Errorf("%w: a pay statement isn't on this pay run", ErrInvalidDocument)
			}
			items = chosen
		}
		out, err = queuePayStatementsInTx(tx, tenant, run, items, time.Now().UTC())
		return err
	})
	if err != nil {
		return EmailPayStatementsResult{}, err
	}
	return out, nil
}

// queuePayStatementsInTx queues one email per item. A statement that is still
// on its way isn't queued twice; one that was sent can be sent again.
func queuePayStatementsInTx(tx core.App, tenant *access.AuthorizedTenant, run *core.Record, items []*core.Record, now time.Time) (EmailPayStatementsResult, error) {
	out := EmailPayStatementsResult{NoEmail: []string{}}
	company := tenant.Company.Id
	for _, item := range items {
		contact, err := tx.FindRecordById(CollectionContacts, item.GetString("contact"))
		if err != nil {
			return out, fmt.Errorf("load pay run employee: %w", err)
		}
		if _, err := mail.ParseAddress(strings.TrimSpace(contact.GetString("email"))); err != nil {
			out.NoEmail = append(out.NoEmail, contact.GetString("display_name"))
			continue
		}
		out.Queued++
		var waiting int
		if err := tx.DB().NewQuery(`
			SELECT COUNT(*) FROM ll_outbox
			WHERE company = {:company} AND kind = {:kind} AND state IN ('pending', 'leased')
			  AND json_extract(payload, '$.item_id') = {:item}
		`).Bind(dbx.Params{"company": company, "kind": PayStatementOutboxKind, "item": item.GetInt64("public_id")}).Row(&waiting); err != nil {
			return out, fmt.Errorf("check for a waiting pay statement: %w", err)
		}
		if waiting > 0 {
			continue
		}
		if _, err := jobs.Enqueue(tx, jobs.Outbox, jobs.Intent{
			CompanyID: company, Kind: PayStatementOutboxKind,
			DedupeKey: "pay-statement:" + item.Id + ":" + strconv.FormatInt(now.UnixNano(), 10),
			Payload:   PayStatementMail{ItemID: item.GetInt64("public_id")},
		}); err != nil {
			return out, err
		}
	}
	if out.Queued == 0 {
		return out, nil
	}
	return out, writeDocumentAuditRow(tx, tenant, now, "pay_run.statements_emailed", "pay_run", run.Id, map[string]any{
		"pay_run_no": run.GetString("pay_run_no"), "count": out.Queued,
	})
}

// PostedPayStatement loads a statement to email, with its employee. A run that
// is no longer posted, or a deleted employee, is ErrDocumentNotFound.
func PostedPayStatement(app core.App, companyID string, itemPublicID int64) (EmployeePayStub, *core.Record, error) {
	item, err := findCompanyRecordByPublicID(app, CollectionPayRunItems, companyID, itemPublicID)
	if err != nil {
		return EmployeePayStub{}, nil, err
	}
	stub, err := employeePayStubByID(app, companyID, item.GetString("contact"), itemPublicID, false)
	if err != nil {
		return EmployeePayStub{}, nil, err
	}
	contact, err := app.FindRecordById(CollectionContacts, item.GetString("contact"))
	if err != nil {
		return EmployeePayStub{}, nil, err
	}
	return stub, contact, nil
}
