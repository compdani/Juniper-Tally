package postingtest

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/audit"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/reporting"
)

func TestStaffAuditReportOwnerGateAndFilters(t *testing.T) {
	env := newReportTest(t)
	date := time.Date(2026, 3, 5, 20, 0, 0, 0, time.UTC)
	if err := env.app.RunInTransaction(func(tx core.App) error {
		return audit.Append(tx, audit.Event{
			CompanyID: env.company.Id, ActorCollection: "users", ActorID: env.member.GetString("user"),
			Action: "contact.updated", ResourceType: "contact", ResourceID: "synthetic-contact", OccurredAt: date,
			Payload: map[string]any{"change": "Oracle audit entry"},
		})
	}); err != nil {
		t.Fatal(err)
	}
	saveJournalRouteRecord(t, env.app, "security_events", map[string]any{
		"recorded_at": date, "company": env.company.Id, "event": "login_failed", "ip_address": "192.0.2.5",
	})
	const bounded = "&start=2026-03-05&end=2026-03-05"
	for _, path := range []string{"/audit-log?action=contact.updated&q=Oracle", "/audit-log?view=security&event=login_failed&q=192.0.2"} {
		var result reporting.Result
		if err := json.Unmarshal(env.get(t, path+bounded, http.StatusOK), &result); err != nil {
			t.Fatal(err)
		}
		if len(result.Tables[0].Rows) != 1 || result.Tables[0].Totals["count"] != float64(1) {
			t.Fatalf("wrong audit table: %+v", result.Tables[0])
		}
	}
	var chain audit.Report
	if err := json.Unmarshal(env.get(t, "/audit-log/verify", http.StatusOK), &chain); err != nil {
		t.Fatal(err)
	}
	if !chain.OK || chain.CheckedRows != 1 {
		t.Fatalf("unexpected verification: %+v", chain)
	}
	env.member.Set("role", auth.RoleAdmin)
	if err := env.app.Save(env.member); err != nil {
		t.Fatal(err)
	}
	env.get(t, "/audit-log?view=security", http.StatusForbidden)
	env.get(t, "/audit-log/verify", http.StatusForbidden)
	env.get(t, "/audit-log/export/xlsx", http.StatusForbidden)
}
