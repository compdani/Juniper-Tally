package apiv1

import (
	"net/http"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"github.com/compdani/lineledger/internal/ledger"
)

// Mirrors ApiController::posting in Laravel: create-then-post runs in one
// transaction, so a post refused for a locked period leaves no draft behind
// and a retry after unlocking doesn't produce a duplicate.
func TestCreateAndPostRollsBackTheDraftWhenPostingFails(t *testing.T) {
	a := newAPITest(t)
	writer := a.issue(a.path, a.token, `["invoices:write"]`)
	customer := setupInvoiceBooks(t, a)

	count := func() int {
		t.Helper()
		recs, err := a.app.FindRecordsByFilter(ledger.CollectionInvoices, "company = {:company}", "", 0, 0, dbx.Params{"company": a.company.Id})
		if err != nil {
			t.Fatal(err)
		}
		return len(recs)
	}

	a.company.Set("lock_date", "2026-05-31")
	if err := a.app.Save(a.company); err != nil {
		t.Fatal(err)
	}
	before := count()
	a.request(http.MethodPost, "/api/v1/invoices", writer.Plaintext, "", invoiceBody("INV-ATOMIC", customer.GetInt("public_id"), true), http.StatusUnprocessableEntity)
	if after := count(); after != before {
		t.Fatalf("refused create-and-post left %d invoice(s) behind", after-before)
	}

	a.company.Set("lock_date", "")
	if err := a.app.Save(a.company); err != nil {
		t.Fatal(err)
	}
	posted := readData[invoiceResource](t, a.request(http.MethodPost, "/api/v1/invoices", writer.Plaintext, "", invoiceBody("INV-ATOMIC", customer.GetInt("public_id"), true), http.StatusCreated))
	if posted.Status != "posted" || count() != before+1 {
		t.Fatalf("retry after unlock = %+v, invoices %d", posted, count()-before)
	}
}
