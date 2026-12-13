package totp

import (
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/stretchr/testify/require"
)

// rfcSecret is the RFC 6238 test secret ("12345678901234567890" in ASCII).
var rfcSecret = []byte("12345678901234567890")

func Test_code_rfc6238Vectors(t *testing.T) {
	t.Parallel()

	// RFC 6238 appendix B, SHA-1 column (8 digits).
	vectors := map[int64]string{
		59:          "94287082",
		1111111109:  "07081804",
		1111111111:  "14050471",
		1234567890:  "89005924",
		2000000000:  "69279037",
		20000000000: "65353130",
	}
	for unix, want := range vectors {
		got := code(rfcSecret, unix/30, 8)
		require.Equal(t, want, got, "unix %d", unix)
	}
}

func Test_code_sixDigitsIsTruncatedVector(t *testing.T) {
	t.Parallel()

	// The last 6 digits of the 8 digit vectors: the code is the same dynamic truncation.
	require.Equal(t, "287082", code(rfcSecret, 59/30, 6))
	require.Equal(t, "287082", Code(rfcSecret, time.Unix(59, 0).UTC()))
	require.Equal(t, "287082", Code(rfcSecret, time.Unix(30, 0).UTC()), "same step, same code")
	require.Equal(t, "081804", Code(rfcSecret, time.Unix(1111111109, 0).UTC()))
}

func TestGenerateSecret(t *testing.T) {
	t.Parallel()

	a, err := GenerateSecret()
	require.NoError(t, err)
	b, err := GenerateSecret()
	require.NoError(t, err)
	require.Len(t, a, secretLength)
	require.NotEqual(t, a, b)

	encoded := EncodeSecret(a)
	require.NotContains(t, encoded, "=")
	for _, c := range encoded {
		require.True(t, unicode.IsUpper(c) || unicode.IsDigit(c), "base32 setup key must be upper case: %q", encoded)
	}

	decoded, err := DecodeSecret(encoded)
	require.NoError(t, err)
	require.Equal(t, a, decoded)
}

func TestDecodeSecret(t *testing.T) {
	t.Parallel()

	secret, err := GenerateSecret()
	require.NoError(t, err)
	encoded := EncodeSecret(secret)

	lowered, err := DecodeSecret(strings.ToLower(encoded))
	require.NoError(t, err)
	require.Equal(t, secret, lowered)

	grouped, err := DecodeSecret(encoded[:4] + " " + encoded[4:8] + "-" + encoded[8:] + "====")
	require.NoError(t, err)
	require.Equal(t, secret, grouped)

	_, err = DecodeSecret("abc") // too short once decoded
	require.Error(t, err)

	_, err = DecodeSecret("not base32!") // invalid characters
	require.Error(t, err)

	_, err = DecodeSecret("")
	require.Error(t, err)
}

func TestKeyURI(t *testing.T) {
	t.Parallel()

	secret, err := GenerateSecret()
	require.NoError(t, err)

	uri := KeyURI("Portainer", "admin", secret)
	require.True(t, strings.HasPrefix(uri, "otpauth://totp/Portainer:admin?"))
	require.Contains(t, uri, "secret="+EncodeSecret(secret))
	require.Contains(t, uri, "issuer=Portainer")
	require.Contains(t, uri, "algorithm=SHA1")
	require.Contains(t, uri, "digits=6")
	require.Contains(t, uri, "period=30")

	account := KeyURI("Portainer", "ops@example.com", secret)
	require.Contains(t, account, "Portainer:ops@example.com")
}

func TestVerify(t *testing.T) {
	t.Parallel()

	secret, err := GenerateSecret()
	require.NoError(t, err)

	now := time.Unix(1_700_000_000, 0).UTC()
	currentStep := StepFor(now)

	step, ok := Verify(secret, Code(secret, now), now, 1)
	require.True(t, ok)
	require.Equal(t, currentStep, step)

	t.Run("accepts the previous and the next step with skew 1", func(t *testing.T) {
		previous := now.Add(-Step)
		step, ok := Verify(secret, Code(secret, previous), now, 1)
		require.True(t, ok)
		require.Equal(t, currentStep-1, step)

		next := now.Add(Step)
		step, ok = Verify(secret, Code(secret, next), now, 1)
		require.True(t, ok)
		require.Equal(t, currentStep+1, step)
	})

	t.Run("rejects codes two steps away with skew 1", func(t *testing.T) {
		_, ok := Verify(secret, Code(secret, now.Add(2*Step)), now, 1)
		require.False(t, ok)
		_, ok = Verify(secret, Code(secret, now.Add(-2*Step)), now, 1)
		require.False(t, ok)
	})

	t.Run("rejects codes outside the skew", func(t *testing.T) {
		_, ok := Verify(secret, Code(secret, now.Add(Step)), now, 0)
		require.False(t, ok)
	})

	t.Run("rejects malformed codes", func(t *testing.T) {
		for _, bad := range []string{"", "12345", "1234567", "12345a", " 123456", "123456 "} {
			_, ok := Verify(secret, bad, now, 1)
			require.False(t, ok, "%q", bad)
		}
	})

	t.Run("rejects the code of another secret", func(t *testing.T) {
		other, err := GenerateSecret()
		require.NoError(t, err)
		_, ok := Verify(other, Code(secret, now), now, 1)
		require.False(t, ok)
	})
}
