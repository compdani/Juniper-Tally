package maintenance

import (
	"strings"
	"testing"
	"time"
)

func TestComposeMailRendersAlternativeAndNormalizedCc(t *testing.T) {
	app := maintenanceApp(t)
	app.Settings().SMTP.Enabled = true
	app.Settings().Meta.SenderAddress = "sender@example.test"
	s := New(app, Settings{})
	message, addresses, _, err := s.composeMail(mailDelivery{
		To: []string{"to@example.test"}, Cc: []string{"Ana Pérez <ana@example.test>"},
		Subject: "Hello", Text: "plain body", HTML: "<p>html body</p>",
	})
	if err != nil {
		t.Fatal(err)
	}
	raw := string(message)
	if !strings.Contains(raw, "Content-Type: multipart/alternative;") ||
		!strings.Contains(raw, "text/plain; charset=utf-8") || !strings.Contains(raw, "text/html; charset=utf-8") ||
		!strings.Contains(raw, "html body") {
		t.Fatalf("message is not multipart/alternative:\n%s", raw)
	}
	if strings.Index(raw, "text/plain") > strings.Index(raw, "text/html") {
		t.Fatal("plain text must precede HTML")
	}
	if !strings.Contains(raw, "Cc: =?utf-8?q?Ana_P=C3=A9rez?= <ana@example.test>\r\n") {
		t.Fatalf("Cc header not normalized:\n%s", raw)
	}
	if len(addresses) != 2 || addresses[1] != "ana@example.test" {
		t.Fatalf("addresses = %v", addresses)
	}

	withFile, _, _, err := s.composeMail(mailDelivery{
		To: []string{"to@example.test"}, Subject: "Hello", Text: "plain", HTML: "<b>rich</b>",
		Attachments: []mailAttachment{{name: "a.pdf", mimeType: "application/pdf", data: []byte("%PDF")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if raw := string(withFile); !strings.Contains(raw, "multipart/mixed") || !strings.Contains(raw, "multipart/alternative") {
		t.Fatalf("attachment message lost its HTML alternative:\n%s", raw)
	}
}

func TestMinuteLimiterEvictsIdleKeys(t *testing.T) {
	l := newMinuteLimiter(2)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 100 {
		l.allow("198.51.100."+string(rune('0'+i%10))+string(rune('0'+i/10)), now)
	}
	if len(l.attempts) != 100 {
		t.Fatalf("keys = %d", len(l.attempts))
	}
	l.allow("203.0.113.1", now.Add(2*time.Minute))
	if len(l.attempts) != 1 {
		t.Fatalf("idle keys kept after the window: %d", len(l.attempts))
	}
}
