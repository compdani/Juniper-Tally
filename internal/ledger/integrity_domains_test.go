package ledger_test

import (
	"context"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"github.com/compdani/lineledger/internal/ledger"
)

func execDomainSQL(t *testing.T, env *journalEnv, query string, params dbx.Params) {
	t.Helper()
	if _, err := env.app.DB().NewQuery(query).Bind(params).Execute(); err != nil {
		t.Fatalf("exec: %v", err)
	}
}

func TestIntegrityFindsPaymentCacheDrift(t *testing.T) {
	env := newJournalEnv(t)
	company := env.company.Id
	execDomainSQL(t, env, `INSERT INTO invoices (id, public_id, company, contact, invoice_no, invoice_date, due_date, status,
		subtotal_cents, tax_cents, total_cents, amount_paid_cents, reconciled_cents, deleted_at, created, updated)
		VALUES ('invdrift0000001', 1, {:company}, '', 'INV-DRIFT', '2026-01-01', '2026-02-01', 'partial', 10000, 0, 10000, 9000, 0, '', '2026-01-01 00:00:00.000Z', '2026-01-01 00:00:00.000Z')`,
		dbx.Params{"company": company})
	execDomainSQL(t, env, `INSERT INTO customer_receipts (id, public_id, company, contact, receipt_no, receipt_date, deposit_to_account,
		amount_cents, status, deleted_at, created, updated)
		VALUES ('recdrift0000001', 2, {:company}, '', 'REC-DRIFT', '2026-01-10', '', 10000, 'posted', '', '2026-01-01 00:00:00.000Z', '2026-01-01 00:00:00.000Z')`,
		dbx.Params{"company": company})
	execDomainSQL(t, env, `INSERT INTO receipt_applications (id, public_id, company, customer_receipt, invoice, amount_cents, created, updated)
		VALUES ('appdrift0000001', 3, {:company}, 'recdrift0000001', 'invdrift0000001', 10000, '2026-01-01 00:00:00.000Z', '2026-01-01 00:00:00.000Z')`,
		dbx.Params{"company": company})

	report, err := ledger.CheckIntegrity(context.Background(), env.app, company)
	if err != nil {
		t.Fatal(err)
	}
	want := map[ledger.IssueCode]bool{
		ledger.IssuePaymentCacheMismatch: false,
	}
	for _, issue := range report.Issues {
		if _, ok := want[issue.Code]; ok {
			want[issue.Code] = true
			if strings.Contains(issue.Message, "invoice") && issue.ExpectedCents != nil && *issue.ExpectedCents != 10_000 {
				t.Fatalf("invoice expected = %d, want 10000", *issue.ExpectedCents)
			}
		}
	}
	for code, found := range want {
		if !found {
			t.Fatalf("missing %s; issues = %+v", code, report.Issues)
		}
	}
}
