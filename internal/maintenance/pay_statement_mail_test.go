package maintenance

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/jobs"
	"github.com/compdani/lineledger/internal/ledger"
)

func newPayStatementFixture(t *testing.T) (f *timeOffMailFixture, run, item *core.Record, outboxID string) {
	t.Helper()
	f = newTimeOffMailFixture(t)
	save := func(collection string, values map[string]any) *core.Record {
		t.Helper()
		col, err := f.app.FindCollectionByNameOrId(collection)
		if err != nil {
			t.Fatal(err)
		}
		rec := core.NewRecord(col)
		rec.Load(values)
		if err := f.app.Save(rec); err != nil {
			t.Fatal(err)
		}
		return rec
	}
	run = save(ledger.CollectionPayRuns, map[string]any{
		"company": f.company.Id, "public_id": 7701, "pay_run_no": "PR-1", "pay_frequency": "biweekly",
		"period_start": "2026-06-01", "period_end": "2026-06-14", "pay_date": "2026-06-20", "status": "posted",
	})
	item = save(ledger.CollectionPayRunItems, map[string]any{
		"company": f.company.Id, "pay_run": run.Id, "contact": f.employee.Id, "public_id": 7801,
		"hours": "80", "regular_pay_cents": 412300, "gross_cents": 412300,
		"employee_deductions_cents": 12300, "net_pay_cents": 400000,
	})
	receipt, err := jobs.Enqueue(f.app, jobs.Outbox, jobs.Intent{
		CompanyID: f.company.Id, Kind: ledger.PayStatementOutboxKind, DedupeKey: "test",
		Payload: ledger.PayStatementMail{ItemID: 7801},
	})
	if err != nil {
		t.Fatal(err)
	}
	return f, run, item, receipt.ID
}

func TestPayStatementIsEmailedAsPDF(t *testing.T) {
	f, _, item, id := newPayStatementFixture(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	portN, _ := strconv.Atoi(port)
	f.app.Settings().SMTP.Enabled = true
	f.app.Settings().SMTP.Host = host
	f.app.Settings().SMTP.Port = portN
	f.app.Settings().Meta.SenderAddress = "sender@example.test"
	messages := make(chan string, 2)
	go acceptTimeOffMail(listener, messages)

	runTimeOffMailWorker(t, f)
	waitTimeOffOutboxState(t, f.app, id, "delivered")
	select {
	case message := <-messages:
		for _, part := range []string{
			"eve@example.test", "Subject: Your pay statement for June 20, 2026",
			"Your pay statement from Notice Brand for June 20, 2026 is attached.", "application/pdf",
		} {
			if !strings.Contains(message, part) {
				t.Fatalf("message missing %q:\n%.2000s", part, message)
			}
		}
		if strings.Contains(message, "4,123.00") || strings.Contains(message, "4,000.00") {
			t.Fatal("the message itself shows pay figures")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no message arrived")
	}
	stored, err := f.app.FindRecordById(ledger.CollectionPayRunItems, item.Id)
	if err != nil {
		t.Fatal(err)
	}
	if stored.GetDateTime("statement_emailed_at").IsZero() {
		t.Fatal("the line doesn't say its statement was emailed")
	}
}

func TestPayStatementIsNotSentOnceItNoLongerApplies(t *testing.T) {
	for name, change := range map[string]func(f *timeOffMailFixture, run *core.Record) *core.Record{
		"run voided": func(_ *timeOffMailFixture, run *core.Record) *core.Record {
			run.Set("status", "voided")
			return run
		},
		"employee deleted": func(f *timeOffMailFixture, _ *core.Record) *core.Record {
			f.employee.Set("deleted_at", time.Now().UTC())
			return f.employee
		},
		"address removed": func(f *timeOffMailFixture, _ *core.Record) *core.Record {
			f.employee.Set("email", "")
			return f.employee
		},
		"company closed": func(f *timeOffMailFixture, _ *core.Record) *core.Record {
			f.company.Set("active", false)
			return f.company
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, run, item, id := newPayStatementFixture(t)
			if err := f.app.Save(change(f, run)); err != nil {
				t.Fatal(err)
			}
			runTimeOffMailWorker(t, f)
			waitTimeOffOutboxState(t, f.app, id, "cancelled")
			stored, err := f.app.FindRecordById(ledger.CollectionPayRunItems, item.Id)
			if err != nil {
				t.Fatal(err)
			}
			if !stored.GetDateTime("statement_emailed_at").IsZero() {
				t.Fatal("a cancelled statement is marked as emailed")
			}
		})
	}
}
