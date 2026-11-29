package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/audit"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/pbtest"
)

func operatorTestApp(t *testing.T) (*core.BaseApp, *core.Record) {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: pbtest.Dir(t)})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ClearBootstrap() })
	if err := app.RunAppMigrations(); err != nil {
		t.Fatal(err)
	}
	collection, err := app.FindCollectionByNameOrId("companies")
	if err != nil {
		t.Fatal(err)
	}
	company := core.NewRecord(collection)
	company.Set("name", "Operator Command Co")
	company.Set("slug", "operator-command-co")
	company.Set("active", true)
	company.Set("fiscal_year_start_month", 1)
	if err := app.Save(company); err != nil {
		t.Fatal(err)
	}
	return app, company
}

func TestAuditVerifyCommandReportsTheChain(t *testing.T) {
	app, company := operatorTestApp(t)
	if err := app.RunInTransaction(func(tx core.App) error {
		return audit.Append(tx, audit.Event{
			CompanyID: company.Id, ActorCollection: "users", ActorID: "fixture",
			Action: "account.created", ResourceType: "account", ResourceID: "fixture-account",
			OccurredAt: time.Now().UTC(), Payload: map[string]any{"code": "1000"},
		})
	}); err != nil {
		t.Fatal(err)
	}
	command := newAuditVerifyCommand(app)
	var output bytes.Buffer
	command.SetOut(&output)
	command.SetErr(&bytes.Buffer{})
	command.SetArgs([]string{company.GetString("slug")})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "checked 1 row(s), 0 issue(s)") || !strings.Contains(output.String(), "Audit chain intact.") {
		t.Fatalf("output = %q", output.String())
	}
	command.SetArgs([]string{"missing-company"})
	if err := command.Execute(); err == nil {
		t.Fatal("missing company succeeded")
	}
}

func TestIntegrityCheckFixRepairsBalanceCache(t *testing.T) {
	app, company := operatorTestApp(t)
	accounts, err := app.FindCollectionByNameOrId(ledger.CollectionAccounts)
	if err != nil {
		t.Fatal(err)
	}
	account := core.NewRecord(accounts)
	account.Load(map[string]any{
		"company": company.Id, "public_id": 1, "code": "1000", "name": "Cash",
		"type": "asset", "subtype": "bank", "normal_balance": "debit", "is_active": true,
		"balance_cents": 123,
	})
	if err := app.Save(account); err != nil {
		t.Fatal(err)
	}
	command := newIntegrityCheckCommand(app)
	command.SetOut(&bytes.Buffer{})
	command.SetErr(&bytes.Buffer{})
	command.SetArgs([]string{company.GetString("slug")})
	if err := command.Execute(); err == nil {
		t.Fatal("drifted balance cache did not fail the check")
	}
	command = newIntegrityCheckCommand(app)
	var output bytes.Buffer
	command.SetOut(&output)
	command.SetErr(&bytes.Buffer{})
	command.SetArgs([]string{company.GetString("slug"), "--fix", "--no-alert"})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "Ledger integrity OK.") {
		t.Fatalf("fix output = %q", output.String())
	}
	stored, err := app.FindRecordById(ledger.CollectionAccounts, account.Id)
	if err != nil || stored.GetInt64("balance_cents") != 0 {
		t.Fatalf("repaired balance = %d, %v", stored.GetInt64("balance_cents"), err)
	}
}

func TestAppUpgradeDryRunAndVerify(t *testing.T) {
	app, company := operatorTestApp(t)
	command := newUpgradeCommand(app)
	var output bytes.Buffer
	command.SetOut(&output)
	command.SetErr(&bytes.Buffer{})
	command.SetArgs([]string{"--dry-run", "--verify", "--company", company.GetString("slug")})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "Dry run") || !strings.Contains(output.String(), "up to date") ||
		!strings.Contains(output.String(), "Integrity check: passed.") {
		t.Fatalf("dry-run output = %q", output.String())
	}
	command = newUpgradeCommand(app)
	command.SetOut(&bytes.Buffer{})
	command.SetErr(&bytes.Buffer{})
	command.SetArgs([]string{"--company", "missing-company"})
	if err := command.Execute(); err == nil {
		t.Fatal("unknown --company succeeded")
	}
}
