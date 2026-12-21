package admin_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestAdminMailEnvLockedFieldsCannotChangeOrBeForgotten(t *testing.T) {
	env := newEnv(t)
	t.Setenv("LINELEDGER_SMTP_HOST", "smtp.env.example.com")
	t.Setenv("LINELEDGER_SMTP_PORT", "2525")

	// Changing an env-locked host is refused.
	env.expect(http.MethodPut, "/api/lineledger/admin/mail",
		`{"host":"smtp.other.example.com","port":2525,"from_address":"books@example.com","from_name":"Acme"}`,
		env.adminTk, http.StatusConflict)
	// So is changing an env-locked port.
	env.expect(http.MethodPut, "/api/lineledger/admin/mail",
		`{"host":"smtp.env.example.com","port":587,"from_address":"books@example.com","from_name":"Acme"}`,
		env.adminTk, http.StatusConflict)
	if env.app.Settings().SMTP.Host == "smtp.other.example.com" {
		t.Fatal("env-locked host was overwritten")
	}
	// Resubmitting the env values while editing unlocked fields works.
	env.expect(http.MethodPut, "/api/lineledger/admin/mail",
		`{"host":"smtp.env.example.com","port":2525,"from_address":"books@example.com","from_name":"Acme"}`,
		env.adminTk, http.StatusOK)
	// Forget cannot wipe env-controlled SMTP.
	payload := env.expect(http.MethodDelete, "/api/lineledger/admin/mail", "", env.adminTk, http.StatusConflict)
	if !strings.Contains(string(payload), "LINELEDGER_SMTP_HOST") {
		t.Fatalf("forget conflict payload = %s", payload)
	}
	if env.app.Settings().SMTP.Host == "" {
		t.Fatal("forget cleared env-locked host")
	}
}

func TestAdminMailPasswordClearedWhenDestinationChanges(t *testing.T) {
	env := newEnv(t)
	save := func(body string) {
		t.Helper()
		env.expect(http.MethodPut, "/api/lineledger/admin/mail", body, env.adminTk, http.StatusOK)
	}
	save(`{"host":"smtp.one.example.com","port":587,"username":"token","password":"s3cret","from_address":"books@example.com","from_name":"Acme"}`)
	if env.app.Settings().SMTP.Password != "s3cret" {
		t.Fatal("password not saved")
	}
	// Same destination with a blank password keeps it.
	save(`{"host":"smtp.one.example.com","port":587,"username":"token","password":"","from_address":"books@example.com","from_name":"Other"}`)
	if env.app.Settings().SMTP.Password != "s3cret" {
		t.Fatal("blank password on same destination cleared it")
	}
	// New host without a new password drops the stored secret.
	save(`{"host":"attacker.example.net","port":587,"username":"token","password":"","from_address":"books@example.com","from_name":"Acme"}`)
	if env.app.Settings().SMTP.Password != "" {
		t.Fatal("password survived a host change")
	}
	// New password with a host change is kept.
	save(`{"host":"smtp.two.example.com","port":587,"username":"token","password":"n3w","from_address":"books@example.com","from_name":"Acme"}`)
	if env.app.Settings().SMTP.Password != "n3w" {
		t.Fatal("explicit password was not saved")
	}
	// Port, TLS and username changes also drop it.
	save(`{"host":"smtp.two.example.com","port":465,"username":"token","from_address":"books@example.com","from_name":"Acme"}`)
	if env.app.Settings().SMTP.Password != "" {
		t.Fatal("password survived a port change")
	}
	save(`{"host":"smtp.two.example.com","port":465,"username":"token","password":"p","from_address":"books@example.com","from_name":"Acme"}`)
	save(`{"host":"smtp.two.example.com","port":465,"username":"token","tls":true,"from_address":"books@example.com","from_name":"Acme"}`)
	if env.app.Settings().SMTP.Password != "" {
		t.Fatal("password survived a TLS change")
	}
	save(`{"host":"smtp.two.example.com","port":465,"username":"token","password":"p","tls":true,"from_address":"books@example.com","from_name":"Acme"}`)
	save(`{"host":"smtp.two.example.com","port":465,"username":"","tls":true,"from_address":"books@example.com","from_name":"Acme"}`)
	if env.app.Settings().SMTP.Password != "" {
		t.Fatal("password survived an empty username")
	}
}

func TestAdminMailHostValidationAndProductionPrivateIPs(t *testing.T) {
	env := newEnv(t)
	for _, host := range []string{"smtp example.com", "smtp/x.example.com", "-bad.example.com", "a..b", "smtp.exämple.com", "fe80::1%eth0"} {
		env.expect(http.MethodPut, "/api/lineledger/admin/mail",
			`{"host":"`+host+`","port":587,"from_address":"books@example.com","from_name":"Acme"}`,
			env.adminTk, http.StatusUnprocessableEntity)
	}
	// Local dev may use loopback relays.
	env.expect(http.MethodPut, "/api/lineledger/admin/mail",
		`{"host":"127.0.0.1","port":1025,"from_address":"books@example.com","from_name":"Acme"}`,
		env.adminTk, http.StatusOK)

	t.Setenv("LINELEDGER_ENV", "production")
	for _, host := range []string{"127.0.0.1", "0.0.0.0", "10.0.0.5", "192.168.1.10", "172.16.0.1", "169.254.169.254", "::1", "fd00::1", "localhost", "::ffff:10.0.0.1"} {
		env.expect(http.MethodPut, "/api/lineledger/admin/mail",
			`{"host":"`+host+`","port":587,"from_address":"books@example.com","from_name":"Acme"}`,
			env.adminTk, http.StatusUnprocessableEntity)
	}
	env.expect(http.MethodPut, "/api/lineledger/admin/mail",
		`{"host":"smtp.example.com","port":587,"from_address":"books@example.com","from_name":"Acme"}`,
		env.adminTk, http.StatusOK)
}
