package audit_test

import (
	"errors"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/audit"
)

func TestAppendValidatesRequestDetails(t *testing.T) {
	app := newMigratedApp(t)
	company := createSyntheticCompany(t, app, "Request Detail Co", "request-detail-co")
	event := func(details audit.RequestDetails) audit.Event {
		return audit.Event{RequestDetails: details, CompanyID: company.Id, ActorCollection: "users",
			ActorID: "staff_1", Action: "account.created", ResourceType: "account", ResourceID: "acc_1"}
	}
	for name, details := range map[string]audit.RequestDetails{
		"ip control":         {ActorIP: "203.0.113.1\r\nX"},
		"ip too long":        {ActorIP: strings.Repeat("1", 65)},
		"user agent newline": {ActorUserAgent: "agent\nInjected: yes"},
		"user agent long":    {ActorUserAgent: strings.Repeat("a", 513)},
		"api key invalid":    {APIKeyID: "key\x00"},
		"api key bad utf8":   {APIKeyID: "\xff"},
	} {
		err := app.RunInTransaction(func(tx core.App) error { return audit.Append(tx, event(details)) })
		if !errors.Is(err, audit.ErrInvalidEvent) {
			t.Errorf("%s: Append = %v, want ErrInvalidEvent", name, err)
		}
	}
	if err := app.RunInTransaction(func(tx core.App) error {
		return audit.Append(tx, event(audit.RequestDetails{ActorIP: " 203.0.113.1 ", ActorUserAgent: "Mozilla/5.0", APIKeyID: "key_1"}))
	}); err != nil {
		t.Fatal(err)
	}
	row, err := app.FindFirstRecordByData(audit.CollectionAuditRows, "company", company.Id)
	if err != nil || row.GetString("actor_ip") != "203.0.113.1" {
		t.Fatalf("stored ip = %q, %v", row.GetString("actor_ip"), err)
	}
}
