package payroll

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

// Mirrors tests/Feature/Payroll/SinValidationTest.php and
// UndecryptableSinExportTest.php, including migration from the earlier Go format.
func TestSINRequiresSecretAndIsBoundToEmployee(t *testing.T) {
	t.Setenv(SINKeyEnvironment, "")
	if _, err := EncryptSIN("", "company", "employee", "046454286"); !errors.Is(err, ErrSINKeyUnavailable) {
		t.Fatalf("encrypt without key: %v", err)
	}
	t.Setenv(SINKeyEnvironment, "0123456789abcdef0123456789abcdef")
	sin, err := NormalizeSIN("046-454-286")
	if err != nil || sin != "046454286" {
		t.Fatal("couldn't normalize fixture")
	}
	legacyKey := sha256.Sum256([]byte("lineledger-sin-v1:company"))
	legacy, err := sinAEAD(legacyKey[:])
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, legacy.NonceSize())
	old := "v1:" + base64.StdEncoding.EncodeToString(legacy.Seal(nonce, nonce, []byte(sin), []byte("company")))
	sealed, err := UpgradeLegacySIN("", "company", "employee", old)
	if err != nil || !strings.HasPrefix(sealed, "v2:") || strings.Contains(sealed, sin) {
		t.Fatal("legacy upgrade did not produce protected ciphertext")
	}
	plain, err := DecryptSIN("", "company", "employee", sealed)
	if err != nil || plain != sin {
		t.Fatal("configured key cannot decrypt the migrated fixture")
	}
	for _, scope := range [][2]string{{"other", "employee"}, {"company", "other"}} {
		if _, err := DecryptSIN("", scope[0], scope[1], sealed); !errors.Is(err, ErrUnreadableSIN) {
			t.Fatalf("record substitution: %v", err)
		}
	}
	t.Setenv(SINKeyEnvironment, "abcdef0123456789abcdef0123456789")
	if _, err := DecryptSIN("", "company", "employee", sealed); !errors.Is(err, ErrUnreadableSIN) {
		t.Fatalf("decrypt under another key: %v", err)
	}
}
