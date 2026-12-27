package apiv1

import (
	"net/http"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"

	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
)

// A key acts with its creator's authority, so it stops with it.
func TestKeysStopWhenTheirCreatorLosesAdminAccess(t *testing.T) {
	a := newAPITest(t)
	issue := func(name string) (string, issuedKey) {
		user, token := a.createMember(a.company.Id, name, auth.RoleAdmin, access.New())
		key := a.issue(a.path, token, `["accounts:read"]`)
		a.request(http.MethodGet, accountsURL, key.Plaintext, "", "", http.StatusOK)
		return user.Id, key
	}
	revoked := func(key issuedKey) bool {
		record, err := a.app.FindRecordById(CollectionAPIKeys, key.ID)
		if err != nil {
			t.Fatal(err)
		}
		return !record.GetDateTime("revoked_at").IsZero()
	}

	removed, removedKey := issue("removed")
	if _, err := auth.RemoveMember(a.app, a.company.Id, a.owner.Id, removed); err != nil {
		t.Fatal(err)
	}
	demoted, demotedKey := issue("demoted")
	if _, err := auth.UpdateMemberAccess(a.app, a.company.Id, a.owner.Id, demoted, auth.RoleAccountant, nil); err != nil {
		t.Fatal(err)
	}
	for _, key := range []issuedKey{removedKey, demotedKey} {
		if !revoked(key) {
			t.Fatal("key was not revoked with its creator's access")
		}
		a.request(http.MethodGet, accountsURL, key.Plaintext, "", "", http.StatusUnauthorized)
	}

	// Access can also end without going through member management.
	suspended, suspendedKey := issue("suspended")
	member, err := a.app.FindFirstRecordByFilter("company_members", "user = {:user}", dbx.Params{"user": suspended})
	if err != nil {
		t.Fatal(err)
	}
	member.Set("active", false)
	if err := a.app.Save(member); err != nil {
		t.Fatal(err)
	}
	a.request(http.MethodGet, accountsURL, suspendedKey.Plaintext, "", "", http.StatusUnauthorized)

	_, kept := issue("kept")
	a.request(http.MethodGet, accountsURL, kept.Plaintext, "", "", http.StatusOK)
}
