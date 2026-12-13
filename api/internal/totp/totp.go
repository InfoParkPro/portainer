package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Step is the time step of the codes, as used by Google Authenticator (RFC 6238, 30 seconds).
const Step = 30 * time.Second

// Digits is the number of digits in a code.
const Digits = 6

// secretLength is the entropy of generated secrets in bytes (RFC 4226 recommends at least 128 bits).
const secretLength = 20

const minSecretLength = 10

var encoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// GenerateSecret returns a new random TOTP shared secret.
func GenerateSecret() ([]byte, error) {
	secret := make([]byte, secretLength)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	return secret, nil
}

// EncodeSecret returns the base32 representation of a secret (the format authenticator apps accept as a setup key).
func EncodeSecret(secret []byte) string {
	return encoding.EncodeToString(secret)
}

// DecodeSecret parses a base32 secret as typed by a user: case-insensitive, spaces, dashes and padding are ignored.
func DecodeSecret(raw string) ([]byte, error) {
	normalized := strings.ToUpper(strings.TrimSpace(raw))
	normalized = strings.NewReplacer(" ", "", "-", "", "=", "").Replace(normalized)

	secret, err := encoding.DecodeString(normalized)
	if err != nil {
		return nil, errors.New("secret must be a valid base32 string")
	}

	if err := ValidateSecret(secret); err != nil {
		return nil, err
	}

	return secret, nil
}

// ValidateSecret checks that a secret has a sane length.
func ValidateSecret(secret []byte) error {
	if len(secret) < minSecretLength {
		return fmt.Errorf("secret must be at least %d bytes", minSecretLength)
	}
	if len(secret) > 128 {
		return errors.New("secret must be at most 128 bytes")
	}
	return nil
}

// KeyURI returns the otpauth:// URI that authenticator apps encode into a QR code.
func KeyURI(issuer, account string, secret []byte) string {
	query := url.Values{}
	query.Set("secret", EncodeSecret(secret))
	query.Set("issuer", issuer)
	query.Set("algorithm", "SHA1")
	query.Set("digits", fmt.Sprintf("%d", Digits))
	query.Set("period", fmt.Sprintf("%d", int(Step/time.Second)))

	uri := url.URL{
		Scheme:   "otpauth",
		Host:     "totp",
		Path:     "/" + issuer + ":" + account,
		RawQuery: query.Encode(),
	}
	return uri.String()
}

// Code returns the TOTP code for the secret at the given time.
func Code(secret []byte, now time.Time) string {
	return code(secret, now.Unix()/int64(Step/time.Second), Digits)
}

// StepFor returns the time step that is current at the given time.
func StepFor(now time.Time) int64 {
	return now.Unix() / int64(Step/time.Second)
}

// Verify reports whether code is valid for the secret at the given time, allowing skewSteps of
// clock drift in both directions. It returns the step the code belongs to; a code matching
// several steps returns the current one, otherwise the first match.
// The caller must reject steps that were already used (replay protection).
func Verify(secret []byte, code string, now time.Time, skewSteps int) (int64, bool) {
	if !IsValidCodeFormat(code) {
		return 0, false
	}

	current := StepFor(now)
	for offset := int64(0); offset <= int64(skewSteps); offset++ {
		steps := []int64{current + offset}
		if offset > 0 {
			steps = append(steps, current-offset)
		}
		for _, step := range steps {
			if subtle.ConstantTimeCompare([]byte(generate(secret, step)), []byte(code)) == 1 {
				return step, true
			}
		}
	}

	return 0, false
}

// IsValidCodeFormat reports whether code looks like a TOTP code.
func IsValidCodeFormat(code string) bool {
	if len(code) != Digits {
		return false
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func generate(secret []byte, step int64) string {
	return code(secret, step, Digits)
}

// code implements RFC 4226 (HOTP) with the counter derived from the time step as per RFC 6238.
func code(secret []byte, step int64, digits int) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))

	mac := hmac.New(sha1.New, secret)
	mac.Write(counter[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	truncated := (uint32(sum[offset])&0x7f)<<24 | uint32(sum[offset+1])<<16 | uint32(sum[offset+2])<<8 | uint32(sum[offset+3])

	return fmt.Sprintf("%0*d", digits, truncated%uint32(pow10(digits)))
}

func pow10(n int) int {
	result := 1
	for i := 0; i < n; i++ {
		result *= 10
	}
	return result
}
