package salesmail

import "testing"

func TestReplyToRejectsInvalidCompanyAddress(t *testing.T) {
	if got := replyTo("Acme", "billing@acme.test"); got != `"Acme" <billing@acme.test>` {
		t.Fatalf("valid reply-to = %q", got)
	}
	for _, bad := range []string{"not-an-address", "a@b.test, c@d.test", "Eve <eve@x.test>", "a@b.test\r\nBcc: x@y.test"} {
		if got := replyTo("Acme", bad); got != "" {
			t.Fatalf("reply-to for %q = %q, want none", bad, got)
		}
	}
}
