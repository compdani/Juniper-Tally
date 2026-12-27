package postingtest

import (
	"net/http"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/web"
)

func TestStaffEmailPayStatements(t *testing.T) {
	env := newEmployeePortalEnv(t)
	action := func(run string) string {
		return web.APIPrefix + "/companies/portal-co/payroll/pay-runs/" + run + "/actions/email-statements"
	}
	queued := func() int {
		t.Helper()
		rows, err := env.app.FindRecordsByFilter("ll_outbox", "company = {:c} && kind = {:k}", "", 0, 0,
			dbx.Params{"c": env.company.Id, "k": ledger.PayStatementOutboxKind})
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}

	env.app.Settings().SMTP.Enabled = false
	refused := env.call(t, http.MethodPost, action("7702"), `{}`, env.token, http.StatusBadRequest)
	if !strings.Contains(refused.Body.String(), "Outgoing email") {
		t.Fatalf("no mail server: %s", refused.Body)
	}
	env.app.Settings().SMTP.Enabled = true
	env.call(t, http.MethodPost, action("7702"), `{}`, env.aliceToken, http.StatusForbidden)
	env.call(t, http.MethodPost, action("7704"), `{}`, env.token, http.StatusConflict)
	env.call(t, http.MethodPost, action("7705"), `{}`, env.token, http.StatusConflict)
	// Bob's line belongs to another run.
	env.call(t, http.MethodPost, action("7702"), `{"item_ids":[7803]}`, env.token, http.StatusBadRequest)
	if n := queued(); n != 0 {
		t.Fatalf("refused requests queued %d emails", n)
	}

	got := env.jsonCall(t, http.MethodPost, action("7702"), `{"item_ids":[7802]}`, env.token, http.StatusOK)
	if got["queued"] != float64(1) || len(got["no_email"].([]any)) != 0 || queued() != 1 {
		t.Fatalf("send = %#v, %d queued", got, queued())
	}
	// Clicking again while it waits doesn't send two.
	env.call(t, http.MethodPost, action("7702"), `{}`, env.token, http.StatusOK)
	if n := queued(); n != 1 {
		t.Fatalf("a second click queued again: %d", n)
	}
	// Once it went out, it can be sent again.
	if _, err := env.app.DB().NewQuery(`UPDATE ll_outbox SET state = 'delivered'`).Execute(); err != nil {
		t.Fatal(err)
	}
	env.call(t, http.MethodPost, action("7702"), `{}`, env.token, http.StatusOK)
	if n := queued(); n != 2 {
		t.Fatalf("resend queued %d in total, want 2", n)
	}

	env.bob.Set("email", "")
	if err := env.app.Save(env.bob); err != nil {
		t.Fatal(err)
	}
	got = env.jsonCall(t, http.MethodPost, action("7703"), `{}`, env.token, http.StatusOK)
	names := got["no_email"].([]any)
	if got["queued"] != float64(0) || len(names) != 1 || names[0] != "Bob Employee" || queued() != 2 {
		t.Fatalf("no address = %#v", got)
	}
}
