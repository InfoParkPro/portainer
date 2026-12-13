package users

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	portainer "github.com/portainer/portainer/api"
	"github.com/portainer/portainer/api/apikey"
	"github.com/portainer/portainer/api/datastore"
	"github.com/portainer/portainer/api/http/security"
	"github.com/portainer/portainer/api/internal/testhelpers"
	"github.com/portainer/portainer/api/internal/totp"
	"github.com/portainer/portainer/api/jwt"
	"github.com/segmentio/encoding/json"
	"github.com/stretchr/testify/require"
)

func newTotpTestUser(t *testing.T, store *datastore.Store) (*portainer.User, *Handler, string) {
	t.Helper()

	user := &portainer.User{ID: 2, Username: "standard", Role: portainer.StandardUserRole}
	require.NoError(t, store.User().Create(user))

	// the elevation tests send many requests in a burst, so they get a generous rate limiter
	jwtService, err := jwt.NewService("1h", store)
	require.NoError(t, err)
	apiKeyService := apikey.NewAPIKeyService(store.APIKeyRepository(), store.User())
	h := NewHandler(
		security.NewRequestBouncer(t.Context(), store, jwtService, apiKeyService),
		security.NewRateLimiter(1000, time.Second, time.Hour, nil),
		apiKeyService,
		security.NewPasswordStrengthChecker(store.SettingsService),
	)
	h.DataStore = store

	jwt, _, err := jwtService.GenerateToken(&portainer.TokenData{ID: user.ID, Username: user.Username, Role: user.Role})
	require.NoError(t, err)

	return user, h, jwt
}

// freezeTotpClock pins the verification clock and returns a generator that moves it forward one
// time step per code, so every code is fresh and never a replay.
func freezeTotpClock(t *testing.T, secret []byte) func() string {
	t.Helper()

	now := time.Now().UTC().Truncate(time.Second)
	totpNow = func() time.Time { return now }
	t.Cleanup(func() { totpNow = time.Now })

	return func() string {
		now = now.Add(totp.Step)
		return totp.Code(secret, now)
	}
}

func serveJSON(t *testing.T, h *Handler, method string, target string, cookie string, apiKey string, payload any) *httptest.ResponseRecorder {
	t.Helper()

	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		require.NoError(t, err)
		body = bytes.NewBuffer(encoded)
	}

	req := httptest.NewRequest(method, target, body)
	req.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		testhelpers.AddTestSecurityCookie(req, cookie)
	}
	if apiKey != "" {
		req.Header.Add("x-api-key", apiKey)
	}

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

// enableTotp runs the setup and confirm flow through the API with a known secret and returns the recovery codes.
func enableTotp(t *testing.T, h *Handler, jwt string, secret []byte) []string {
	t.Helper()

	rr := serveJSON(t, h, http.MethodPost, "/users/me/totp/setup", jwt, "", totpSetupPayload{Secret: totp.EncodeSecret(secret)})
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	var setup totpSetupResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &setup))
	require.Equal(t, totp.EncodeSecret(secret), setup.Secret)
	require.True(t, strings.HasPrefix(setup.URI, "otpauth://totp/Portainer:standard?"), setup.URI)
	require.Contains(t, setup.URI, "secret="+setup.Secret)

	rr = serveJSON(t, h, http.MethodPost, "/users/me/totp/confirm", jwt, "", totpConfirmPayload{Secret: setup.Secret, Code: totp.Code(secret, totpNow())})
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	var confirmed totpConfirmResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &confirmed))
	require.Len(t, confirmed.RecoveryCodes, recoveryCodeCount)

	return confirmed.RecoveryCodes
}

func Test_userTotpLifecycle(t *testing.T) {
	_, store := datastore.MustNewTestStore(t, true, true)
	_, h, jwt := newTotpTestUser(t, store)

	t.Run("reports two-factor elevation as disabled initially", func(t *testing.T) {
		rr := serveJSON(t, h, http.MethodGet, "/users/me/totp", jwt, "", nil)
		require.Equal(t, http.StatusOK, rr.Code)
		require.JSONEq(t, `{"enabled":false,"recoveryCodesRemaining":0}`, rr.Body.String())
	})

	t.Run("generates a secret when none is supplied", func(t *testing.T) {
		rr := serveJSON(t, h, http.MethodPost, "/users/me/totp/setup", jwt, "", totpSetupPayload{})
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		var setup totpSetupResponse
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &setup))
		_, err := totp.DecodeSecret(setup.Secret)
		require.NoError(t, err)
		require.Contains(t, setup.URI, "secret="+setup.Secret)
	})

	t.Run("rejects an invalid supplied secret", func(t *testing.T) {
		rr := serveJSON(t, h, http.MethodPost, "/users/me/totp/setup", jwt, "", totpSetupPayload{Secret: "abc"})
		require.Equal(t, http.StatusBadRequest, rr.Code)
	})

	secret, err := totp.GenerateSecret()
	require.NoError(t, err)

	t.Run("rejects a wrong confirmation code", func(t *testing.T) {
		rr := serveJSON(t, h, http.MethodPost, "/users/me/totp/confirm", jwt, "", totpConfirmPayload{Secret: totp.EncodeSecret(secret), Code: "000000"})
		require.Equal(t, http.StatusForbidden, rr.Code)
	})

	t.Run("enables two-factor elevation with the user's own secret", func(t *testing.T) {
		recoveryCodes := enableTotp(t, h, jwt, secret)
		for _, code := range recoveryCodes {
			require.Len(t, code, recoveryCodeLength)
		}

		rr := serveJSON(t, h, http.MethodGet, "/users/me/totp", jwt, "", nil)
		require.JSONEq(t, `{"enabled":true,"recoveryCodesRemaining":8}`, rr.Body.String())

		rr = serveJSON(t, h, http.MethodPost, "/users/me/totp/setup", jwt, "", nil)
		require.Equal(t, http.StatusBadRequest, rr.Code, "cannot set up again while enabled")

		rr = serveJSON(t, h, http.MethodGet, "/users/me", jwt, "", nil)
		require.Equal(t, http.StatusOK, rr.Code)
		require.NotContains(t, rr.Body.String(), totp.EncodeSecret(secret), "the secret must not leak in user responses")
		for _, code := range recoveryCodes {
			require.NotContains(t, rr.Body.String(), code)
		}
	})

	t.Run("disables two-factor elevation", func(t *testing.T) {
		rr := serveJSON(t, h, http.MethodDelete, "/users/me/totp", jwt, "", nil)
		require.Equal(t, http.StatusNoContent, rr.Code)

		rr = serveJSON(t, h, http.MethodGet, "/users/me/totp", jwt, "", nil)
		require.JSONEq(t, `{"enabled":false,"recoveryCodesRemaining":0}`, rr.Body.String())
	})
}

func Test_userElevateAccessToken(t *testing.T) {
	_, store := datastore.MustNewTestStore(t, true, true)
	user, h, jwt := newTotpTestUser(t, store)
	apiKeyService := apikey.NewAPIKeyService(store.APIKeyRepository(), store.User())
	_ = apiKeyService

	rawKey, apiKey, err := apiKeyService.GenerateApiKey(*user, "agent")
	require.NoError(t, err)
	apiKey.AccessPreset = portainer.APIKeyAccessPresetPower
	require.NoError(t, apiKeyService.UpdateAPIKey(apiKey))

	elevationURL := "/users/me/tokens/" + itoa(int(apiKey.ID)) + "/elevation"

	secret, err := totp.GenerateSecret()
	require.NoError(t, err)
	freshCode := freezeTotpClock(t, secret)

	t.Run("rejects elevation when two-factor is not enabled", func(t *testing.T) {
		rr := serveJSON(t, h, http.MethodPost, elevationURL, "", rawKey, accessTokenElevationPayload{Code: freshCode(), Duration: "30m"})
		require.Equal(t, http.StatusBadRequest, rr.Code)
	})

	recoveryCodes := enableTotp(t, h, jwt, secret)

	t.Run("rejects cookie authentication", func(t *testing.T) {
		rr := serveJSON(t, h, http.MethodPost, elevationURL, jwt, "", accessTokenElevationPayload{Code: freshCode(), Duration: "30m"})
		require.Equal(t, http.StatusBadRequest, rr.Code)
	})

	t.Run("rejects invalid durations", func(t *testing.T) {
		rr := serveJSON(t, h, http.MethodPost, elevationURL, "", rawKey, accessTokenElevationPayload{Code: "123456", Duration: "4h"})
		require.Equal(t, http.StatusBadRequest, rr.Code)
	})

	t.Run("elevates a power token to manage for 30 minutes", func(t *testing.T) {
		code := freshCode()
		before := totpNow().Unix()
		rr := serveJSON(t, h, http.MethodPost, elevationURL, "", rawKey, accessTokenElevationPayload{Code: code, Duration: "30m"})
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		var resp apiKeyResponse
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
		require.Equal(t, portainer.APIKeyAccessPresetPower, resp.AccessPreset)
		require.Equal(t, portainer.APIKeyAccessPresetManage, resp.TemporaryAccessPreset)
		require.Equal(t, portainer.APIKeyAccessPresetManage, resp.EffectiveAccessPreset)
		require.InDelta(t, before+30*60, resp.TemporaryAccessExpiresAt, 5)

		// every elevation attempt is recorded, including the three failed ones above
		logs, err := store.UserActivityLog().Logs()
		require.NoError(t, err)
		require.Len(t, logs, 4)
		last := logs[len(logs)-1]
		require.Equal(t, "access_token_elevation", last.Action)
		require.Equal(t, "standard", last.Username)
		require.Equal(t, "agent", last.APIKey)
		require.Equal(t, int(apiKey.ID), last.APIKeyID)
		require.JSONEq(t, `{"duration":"30m","success":true,"keyID":"`+itoa(int(apiKey.ID))+`"}`, string(last.Payload))
		require.NotContains(t, string(last.Payload), code, "the code itself is never recorded")
	})

	t.Run("rejects a replayed code", func(t *testing.T) {
		code := freshCode()
		rr := serveJSON(t, h, http.MethodPost, elevationURL, "", rawKey, accessTokenElevationPayload{Code: code, Duration: "1h"})
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

		rr = serveJSON(t, h, http.MethodPost, elevationURL, "", rawKey, accessTokenElevationPayload{Code: code, Duration: "1h"})
		require.Equal(t, http.StatusForbidden, rr.Code, "a code is accepted once")
	})

	t.Run("the elevated token cannot create a permanent manage token", func(t *testing.T) {
		// the token is elevated right now: a generic manage request succeeds...
		rr := serveJSON(t, h, http.MethodGet, "/users/me/current-api-key", "", rawKey, nil)
		require.Equal(t, http.StatusOK, rr.Code)
		var current apiKeyResponse
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &current))
		require.Equal(t, portainer.APIKeyAccessPresetManage, current.EffectiveAccessPreset)

		// ...but minting a new access token is refused
		rr = serveJSON(t, h, http.MethodPost, "/users/"+itoa(int(user.ID))+"/tokens", "", rawKey, map[string]any{"description": "forever", "password": "x"})
		require.Equal(t, http.StatusForbidden, rr.Code)
		require.Contains(t, rr.Body.String(), "elevated temporarily to manage cannot manage users, access tokens or two-factor settings")

		rr = serveJSON(t, h, http.MethodPut, "/users/"+itoa(int(user.ID))+"/tokens/"+itoa(int(apiKey.ID)), "", rawKey, userAccessTokenUpdatePayload{AccessPreset: portainer.APIKeyAccessPresetManage})
		require.Equal(t, http.StatusForbidden, rr.Code)

		rr = serveJSON(t, h, http.MethodDelete, "/users/me/totp", "", rawKey, nil)
		require.Equal(t, http.StatusForbidden, rr.Code)
	})

	t.Run("accepts a recovery code once", func(t *testing.T) {
		rr := serveJSON(t, h, http.MethodPost, elevationURL, "", rawKey, accessTokenElevationPayload{Code: strings.ToUpper(recoveryCodes[0]), Duration: "1h"})
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

		rr = serveJSON(t, h, http.MethodPost, elevationURL, "", rawKey, accessTokenElevationPayload{Code: recoveryCodes[0], Duration: "1h"})
		require.Equal(t, http.StatusForbidden, rr.Code)

		rr = serveJSON(t, h, http.MethodGet, "/users/me/totp", "", rawKey, nil)
		require.JSONEq(t, `{"enabled":true,"recoveryCodesRemaining":7}`, rr.Body.String())
	})

	t.Run("locks the token after five invalid codes", func(t *testing.T) {
		rr := (*httptest.ResponseRecorder)(nil)
		for attempts := 0; attempts < elevationMaxFailures+2; attempts++ {
			rr = serveJSON(t, h, http.MethodPost, elevationURL, "", rawKey, accessTokenElevationPayload{Code: "000000", Duration: "30m"})
			if rr.Code == http.StatusTooManyRequests {
				break
			}
			require.Equal(t, http.StatusForbidden, rr.Code, "attempt %d", attempts+1)
		}
		require.Equal(t, http.StatusTooManyRequests, rr.Code)
		require.Contains(t, rr.Body.String(), "Too many invalid codes")

		rr = serveJSON(t, h, http.MethodPost, elevationURL, "", rawKey, accessTokenElevationPayload{Code: freshCode(), Duration: "30m"})
		require.Equal(t, http.StatusTooManyRequests, rr.Code, "a valid code is refused while the token is locked")
	})

	t.Run("a token cannot elevate another token", func(t *testing.T) {
		otherRaw, other, err := apiKeyService.GenerateApiKey(*user, "other")
		require.NoError(t, err)
		other.AccessPreset = portainer.APIKeyAccessPresetPower
		require.NoError(t, apiKeyService.UpdateAPIKey(other))

		rr := serveJSON(t, h, http.MethodPost, "/users/me/tokens/"+itoa(int(apiKey.ID))+"/elevation", "", otherRaw, accessTokenElevationPayload{Code: recoveryCodes[1], Duration: "30m"})
		require.Equal(t, http.StatusForbidden, rr.Code)
	})

	t.Run("a manage token does not need elevation", func(t *testing.T) {
		manageRaw, manage, err := apiKeyService.GenerateApiKey(*user, "manage")
		require.NoError(t, err)
		rr := serveJSON(t, h, http.MethodPost, "/users/me/tokens/"+itoa(int(manage.ID))+"/elevation", "", manageRaw, accessTokenElevationPayload{Code: freshCode(), Duration: "30m"})
		require.Equal(t, http.StatusBadRequest, rr.Code)
	})

	t.Run("a disabled token cannot be elevated", func(t *testing.T) {
		disabledRaw, disabled, err := apiKeyService.GenerateApiKey(*user, "disabled")
		require.NoError(t, err)
		disabled.AccessPreset = portainer.APIKeyAccessPresetDisabled
		require.NoError(t, apiKeyService.UpdateAPIKey(disabled))

		rr := serveJSON(t, h, http.MethodPost, "/users/me/tokens/"+itoa(int(disabled.ID))+"/elevation", "", disabledRaw, accessTokenElevationPayload{Code: freshCode(), Duration: "30m"})
		require.Equal(t, http.StatusForbidden, rr.Code)
	})
}

func itoa(i int) string {
	return strconv.Itoa(i)
}
