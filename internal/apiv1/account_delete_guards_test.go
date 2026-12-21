package apiv1

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/compdani/lineledger/internal/ledger"
)

// TestAccountDeleteRefusesSystemParentAndInUseAccounts proves a soft delete is
// refused for a system account, a parent of live sub-accounts, and an account
// still used by an item, tax agency or document line.
func TestAccountDeleteRefusesSystemParentAndInUseAccounts(t *testing.T) {
	a := newAPITest(t)
	writer := a.issue(a.path, a.token, `["accounts:write"]`)
	del := func(pubID int64, want int) {
		t.Helper()
		a.request(http.MethodDelete, fmt.Sprintf("%s/%d", accountsURL, pubID), writer.Plaintext, "", "", want)
	}

	system := a.bankRecAccount(a.company.Id, 801, "2000", "Accounts Payable", "liability", "accounts_payable", "credit", "")
	system.Set("is_system", true)
	if err := a.app.Save(system); err != nil {
		t.Fatal(err)
	}
	del(801, http.StatusConflict)

	parent := a.bankRecAccount(a.company.Id, 802, "6000", "Office", "expense", "expense", "debit", "")
	child := a.bankRecAccount(a.company.Id, 803, "6010", "Supplies", "expense", "expense", "debit", "")
	child.Set("parent", parent.Id)
	if err := a.app.Save(child); err != nil {
		t.Fatal(err)
	}
	del(802, http.StatusConflict)

	income := a.bankRecAccount(a.company.Id, 804, "4000", "Sales", "income", "income", "credit", "")
	item := a.save("items", map[string]any{
		"company": a.company.Id, "public_id": 805, "name": "Widget", "type": "service", "is_active": true,
		"income_account": income.Id,
	})
	del(804, http.StatusConflict)

	liability := a.bankRecAccount(a.company.Id, 806, "2200", "Sales Tax Payable", "liability", "tax_payable", "credit", "")
	a.save("tax_agencies", map[string]any{
		"company": a.company.Id, "public_id": 807, "name": "State", "liability_account": liability.Id, "is_active": true,
	})
	del(806, http.StatusConflict)

	// Once nothing depends on them, the child, then the parent, then the item's
	// account delete.
	del(803, http.StatusNoContent)
	del(802, http.StatusNoContent)
	if err := a.app.Delete(item); err != nil {
		t.Fatal(err)
	}
	del(804, http.StatusNoContent)
	for _, id := range []string{system.Id, liability.Id} {
		rec, err := a.app.FindRecordById(ledger.CollectionAccounts, id)
		if err != nil || rec.GetString("deleted_at") != "" {
			t.Fatalf("refused account %s was deleted: %v", id, err)
		}
	}
}
