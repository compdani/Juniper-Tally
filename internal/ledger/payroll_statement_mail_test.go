package ledger_test

import (
	"context"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"github.com/compdani/lineledger/internal/ledger"
)

// Posting emails the statements only when the company asked for it and the
// server can send mail. It posts either way.
func TestPostingAPayRunEmailsStatementsWhenTurnedOn(t *testing.T) {
	for _, test := range []struct {
		name          string
		setting, smtp bool
		want          int
	}{
		{"off", false, true, 0},
		{"no mail server", true, false, 0},
		{"on", true, true, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			env := newAccountEnv(t)
			svc := ledger.NewServiceWithTaxCalculator(env.app, env.access, fixedPayrollTax{})
			ctx := context.Background()
			env.company.Set("payroll_email_statements", test.setting)
			if err := env.app.Save(env.company); err != nil {
				t.Fatal(err)
			}
			env.app.Settings().SMTP.Enabled = test.smtp
			var lines []ledger.PayRunLineInput
			for _, contact := range []ledger.ContactInput{
				{DisplayName: "Alice", Email: "alice@example.test", IsEmployee: true, Active: true},
				{DisplayName: "Ben", IsEmployee: true, Active: true},
			} {
				saved := must[ledger.ContactResult](t)(svc.SaveContact(ctx, env.actor, env.company.Id, contact))
				if _, err := svc.SaveEmployeePayrollProfile(ctx, env.actor, env.company.Id, ledger.EmployeePayrollProfileInput{
					ContactID: saved.ID, PayFrequency: "biweekly", PayType: "salary", RateCents: 7800000, Active: true,
				}); err != nil {
					t.Fatal(err)
				}
				lines = append(lines, ledger.PayRunLineInput{ContactID: saved.ID})
			}
			run := must[ledger.PayRunResult](t)(svc.CreateAndCalculatePayRun(ctx, env.actor, env.company.Id, ledger.PayRunInput{
				PayFrequency: "biweekly", PeriodStart: "2026-02-01", PeriodEnd: "2026-02-14", PayDate: "2026-02-15", Items: lines,
			}))
			posted := must[ledger.PayRunResult](t)(svc.PostPayRun(ctx, env.actor, env.company.Id, run.ID, ledger.PayRunPostingAccounts{}))
			if posted.Status != "posted" {
				t.Fatalf("status = %s", posted.Status)
			}
			rows, err := env.app.FindRecordsByFilter("ll_outbox", "kind = {:kind}", "", 0, 0, dbx.Params{"kind": ledger.PayStatementOutboxKind})
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != test.want {
				t.Fatalf("queued %d emails, want %d", len(rows), test.want)
			}
			if test.want == 0 {
				if posted.Statements != nil {
					t.Fatalf("statements = %+v", posted.Statements)
				}
				return
			}
			if s := posted.Statements; s == nil || s.Queued != 1 || len(s.NoEmail) != 1 || s.NoEmail[0] != "Ben" {
				t.Fatalf("statements = %+v", s)
			}
		})
	}
}
