package auth_test

import (
	"crypto/sha1"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/compdani/lineledger/internal/auth"
)

func TestCompromisedPasswordScreening(t *testing.T) {
	password := "CompromisedPassword!1"
	sum := sha1.Sum([]byte(password))
	hash := strings.ToUpper(hex.EncodeToString(sum[:]))
	prefix, suffix := hash[:5], hash[5:]

	var requestedPaths []string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestedPaths = append(requestedPaths, r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/range/"+prefix) {
			_, _ = w.Write([]byte("0000000000000000000000000000000000A:1\r\n" + suffix + ":42\r\n"))
			return
		}
		_, _ = w.Write([]byte("0000000000000000000000000000000000A:1\r\n"))
	}))
	defer fake.Close()

	auth.SetPasswordScreener(&auth.PasswordScreener{URL: fake.URL + "/range/", Client: fake.Client()})
	t.Cleanup(func() { auth.SetPasswordScreener(nil) })

	if err := auth.ValidateNewStaffPassword(t.Context(), password); err == nil || !strings.Contains(err.Error(), "data leak") {
		t.Fatalf("compromised password err = %v, want data-leak error", err)
	}
	if len(requestedPaths) != 1 || requestedPaths[0] != "/range/"+prefix {
		t.Fatalf("range requests = %v, want exactly /range/%s", requestedPaths, prefix)
	}
	for _, path := range requestedPaths {
		if strings.Contains(path, suffix) {
			t.Fatalf("full hash suffix leaked in request path %q", path)
		}
	}

	requestedPaths = nil
	if err := auth.ValidateNewStaffPassword(t.Context(), "UnlistedPassword!9"); err != nil {
		t.Fatalf("unlisted password should pass: %v", err)
	}
}

func TestCompromisedPasswordScreeningFailsOpenAndIsOffWhenUnconfigured(t *testing.T) {
	auth.SetPasswordScreener(nil)
	if err := auth.ValidateNewStaffPassword(t.Context(), "CompromisedPassword!1"); err != nil {
		t.Fatalf("screening must be off when unconfigured: %v", err)
	}

	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusInternalServerError)
	}))
	defer broken.Close()
	auth.SetPasswordScreener(&auth.PasswordScreener{URL: broken.URL + "/range/", Client: broken.Client()})
	t.Cleanup(func() { auth.SetPasswordScreener(nil) })
	if err := auth.ValidateNewStaffPassword(t.Context(), "CompromisedPassword!1"); err != nil {
		t.Fatalf("a provider outage must fail open: %v", err)
	}
}

func TestStaffSignupRejectsCompromisedPassword(t *testing.T) {
	env := newTestEnv(t)
	if err := auth.SetRegistrationsEnabled(env.app, true); err != nil {
		t.Fatal(err)
	}
	password := "CompromisedPassword!1"
	sum := sha1.Sum([]byte(password))
	hash := strings.ToUpper(hex.EncodeToString(sum[:]))
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(hash[5:] + ":7\r\n"))
	}))
	defer fake.Close()
	auth.SetPasswordScreener(&auth.PasswordScreener{URL: fake.URL + "/", Client: fake.Client()})
	t.Cleanup(func() { auth.SetPasswordScreener(nil) })

	res := env.do(http.MethodPost, "/api/collections/users/records", map[string]any{
		"name": "Leaked Password", "email": "leaked.password@example.test",
		"password": password, "passwordConfirm": password,
		"terms": true,
	}, "")
	expectStatus(t, res, http.StatusBadRequest, "compromised signup password")
	if !strings.Contains(string(res.body), "data leak") {
		t.Fatalf("signup body = %s, want data-leak message", string(res.body))
	}
	if _, err := env.app.FindAuthRecordByEmail(auth.CollectionUsers, "leaked.password@example.test"); err == nil {
		t.Fatal("compromised signup created an account")
	}
}

func TestStaffSignInMintsDistinctSessionTokens(t *testing.T) {
	env := newTestEnv(t)
	staff := env.createStaff("distinct.sessions@example.test", true, true)

	first := env.signInStaff(staff.Email(), testStaffPass, map[string]string{"User-Agent": "First/1.0"})
	second := env.signInStaff(staff.Email(), testStaffPass, map[string]string{"User-Agent": "Second/2.0"})
	if first == second {
		t.Fatal("two sign-ins in the same second returned the same bearer token")
	}
	rows, err := env.app.FindRecordsByFilter(auth.CollectionStaffSessions, "user = {:u}", "", 0, 0, map[string]any{"u": staff.Id})
	if err != nil || len(rows) != 2 {
		t.Fatalf("session rows = %d, err=%v", len(rows), err)
	}
	seen := map[string]bool{}
	for _, row := range rows {
		fingerprint := row.GetString("token_fingerprint")
		if fingerprint == "" || seen[fingerprint] {
			t.Fatalf("session fingerprints = %+v", rows)
		}
		seen[fingerprint] = true
	}
	expectStatus(t, env.do(http.MethodGet, "/api/collections/users/records/"+staff.Id, nil, first), http.StatusOK, "first session")
	expectStatus(t, env.do(http.MethodGet, "/api/collections/users/records/"+staff.Id, nil, second), http.StatusOK, "second session")
}
