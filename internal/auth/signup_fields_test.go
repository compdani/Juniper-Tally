package auth_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/compdani/lineledger/internal/auth"
)

func TestSignupRejectsServerControlledProfileFields(t *testing.T) {
	for field, value := range map[string]any{
		"current_company":        "abcdefghijklmno",
		"two_factor_enrolled_at": "2026-01-01 00:00:00.000Z",
		"disabled_by":            "someone@example.test",
		"id":                     "attackerchosen1",
	} {
		t.Run(field, func(t *testing.T) {
			env := newTestEnv(t, auth.Options{
				Turnstile: &auth.TurnstilePolicy{
					Enabled: true,
					Verify: func(_ context.Context, token, _ string, _ bool) error {
						if token != "valid-turnstile-token" {
							return errors.New("bad turnstile token")
						}
						return nil
					},
				},
			})
			if err := auth.SetRegistrationsEnabled(env.app, true); err != nil {
				t.Fatal(err)
			}
			res := env.do(http.MethodPost, "/api/collections/users/records", map[string]any{
				"name":            "Injector",
				"email":           "injector@example.test",
				"password":        testStaffPass,
				"passwordConfirm": testStaffPass,
				field:             value,
				"turnstileToken":  "valid-turnstile-token",
				"terms":           true,
			}, "")
			expectStatus(t, res, http.StatusBadRequest, "signup rejects "+field+" injection")
			if _, err := env.app.FindAuthRecordByEmail(auth.CollectionUsers, "injector@example.test"); err == nil {
				t.Fatal("a signup with server-controlled fields created an account")
			}
		})
	}
}
