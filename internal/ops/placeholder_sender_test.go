package ops

import "testing"

func TestProductionRejectsPlaceholderSender(t *testing.T) {
	for address, placeholder := range map[string]bool{
		"support@example.com":          true,
		"no-reply@mail.example.com":    true,
		"books@ledger.test":            true,
		"a@example.org":                true,
		"no-reply@juniper-tally.app":   false,
		"billing@notexample.com":       false,
		"no-reply@ledger.example.com.": true,
	} {
		if got := placeholderSender(address); got != placeholder {
			t.Errorf("placeholderSender(%q) = %v, want %v", address, got, placeholder)
		}
	}
	cfg := Config{
		Environment: EnvironmentProduction, PublicURL: "https://ledger.juniper-tally.app", AppName: "Books",
		SenderName: "Books", SenderAddress: "support@example.com",
		SMTP: SMTPConfig{Enabled: true, Host: "smtp.juniper-tally.app", Port: 587},
		Logs: LogsConfig{MaxDays: 7},
	}
	if _, err := normalizeConfig(cfg); err == nil {
		t.Fatal("production accepted PocketBase's placeholder sender")
	}
	cfg.Environment = EnvironmentLocal
	if _, err := normalizeConfig(cfg); err != nil {
		t.Fatalf("local placeholder sender: %v", err)
	}
}
