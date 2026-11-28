package payroll

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"unicode"
)

const SINKeyEnvironment = "LINELEDGER_PAYROLL_SIN_KEY"

var (
	ErrSINKeyUnavailable = errors.New("payroll SIN encryption requires a configured 32-byte key")
	ErrUnreadableSIN     = errors.New("employee Social Insurance Number cannot be decrypted")
	ErrInvalidSIN        = errors.New("Social Insurance Number must be nine digits and pass its check digit")
)

// NormalizeSIN accepts the same input formats as Laravel and maps the
// government no-SIN placeholder to an empty value.
func NormalizeSIN(value string) (string, error) {
	var digits strings.Builder
	for _, r := range strings.TrimSpace(value) {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case unicode.IsSpace(r) || r == '-':
		default:
			return "", ErrInvalidSIN
		}
	}
	text := digits.String()
	if text == "000000000" || strings.TrimSpace(value) == "" {
		return "", nil
	}
	if len(text) != 9 {
		return "", ErrInvalidSIN
	}
	var sum int
	for i, digit := range []byte(text) {
		n := int(digit - '0')
		if i%2 == 1 {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
	}
	if sum%10 != 0 {
		return "", ErrInvalidSIN
	}
	return text, nil
}

func payrollSINKey(settingsKeyEnvironment string) ([]byte, error) {
	secret := os.Getenv(SINKeyEnvironment)
	if secret == "" && settingsKeyEnvironment != "" {
		secret = os.Getenv(settingsKeyEnvironment)
	}
	if len(secret) != 32 {
		decoded, err := base64.StdEncoding.DecodeString(secret)
		if err != nil || len(decoded) != 32 {
			return nil, ErrSINKeyUnavailable
		}
		secret = string(decoded)
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("lineledger/payroll/sin/v2"))
	return mac.Sum(nil), nil
}

func sinAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func EncryptSIN(settingsKeyEnvironment, companyID, contactID, value string) (string, error) {
	key, err := payrollSINKey(settingsKeyEnvironment)
	if err != nil {
		return "", err
	}
	aead, err := sinAEAD(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := aead.Seal(nonce, nonce, []byte(value), []byte(companyID+"/"+contactID))
	return "v2:" + base64.StdEncoding.EncodeToString(sealed), nil
}

func DecryptSIN(settingsKeyEnvironment, companyID, contactID, sealed string) (string, error) {
	if sealed == "" {
		return "", nil
	}
	if !strings.HasPrefix(sealed, "v2:") {
		return "", ErrUnreadableSIN
	}
	key, err := payrollSINKey(settingsKeyEnvironment)
	if err != nil {
		return "", err
	}
	return openSIN(key, companyID+"/"+contactID, strings.TrimPrefix(sealed, "v2:"))
}

func openSIN(key []byte, scope, encoded string) (string, error) {
	aead, err := sinAEAD(key)
	if err != nil {
		return "", err
	}
	sealed, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(sealed) < aead.NonceSize() {
		return "", ErrUnreadableSIN
	}
	plain, err := aead.Open(nil, sealed[:aead.NonceSize()], sealed[aead.NonceSize():], []byte(scope))
	if err != nil {
		return "", ErrUnreadableSIN
	}
	return string(plain), nil
}

// UpgradeLegacySIN is reserved for upgrading the prior company-derived cipher.
func UpgradeLegacySIN(settingsKeyEnvironment, companyID, contactID, sealed string) (string, error) {
	if !strings.HasPrefix(sealed, "v1:") {
		return "", ErrUnreadableSIN
	}
	legacyKey := sha256.Sum256([]byte("lineledger-sin-v1:" + companyID))
	value, err := openSIN(legacyKey[:], companyID, strings.TrimPrefix(sealed, "v1:"))
	if err != nil {
		return "", err
	}
	return EncryptSIN(settingsKeyEnvironment, companyID, contactID, value)
}
