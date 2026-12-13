package users

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"math/big"
	"net/http"
	"strings"
	"time"

	portainer "github.com/portainer/portainer/api"
	"github.com/portainer/portainer/api/http/security"
	"github.com/portainer/portainer/api/internal/totp"
	httperror "github.com/portainer/portainer/pkg/libhttp/error"
	"github.com/portainer/portainer/pkg/libhttp/request"
	"github.com/portainer/portainer/pkg/libhttp/response"
)

const (
	// recoveryCodeCount is the number of one-time recovery codes issued when two-factor elevation is enabled.
	recoveryCodeCount = 8
	// recoveryCodeLength is the number of characters in a recovery code.
	recoveryCodeLength = 10
	// totpIssuer is the account name shown in authenticator apps.
	totpIssuer = "Portainer"
)

// totpNow is the clock used for code verification; replaced in tests.
var totpNow = time.Now

// recoveryCodeAlphabet avoids characters that are easy to confuse when typing a code.
const recoveryCodeAlphabet = "abcdefghijkmnpqrstuvwxyz23456789"

type totpStatusResponse struct {
	Enabled                bool `json:"enabled" example:"true"`
	RecoveryCodesRemaining int  `json:"recoveryCodesRemaining" example:"5"`
}

type totpSetupPayload struct {
	// Secret is an optional base32 secret chosen by the user; when empty a new secret is generated.
	Secret string `json:"secret"`
}

func (payload *totpSetupPayload) Validate(r *http.Request) error {
	if strings.TrimSpace(payload.Secret) == "" {
		return nil
	}
	if _, err := totp.DecodeSecret(payload.Secret); err != nil {
		return err
	}
	return nil
}

type totpSetupResponse struct {
	Secret string `json:"secret" example:"JBSWY3DPEHPK3PXP"`
	URI    string `json:"uri" example:"otpauth://totp/Portainer:admin?secret=..."`
}

type totpConfirmPayload struct {
	Secret string `json:"secret" example:"JBSWY3DPEHPK3PXP"`
	Code   string `json:"code" example:"123456"`
}

func (payload *totpConfirmPayload) Validate(r *http.Request) error {
	if strings.TrimSpace(payload.Secret) == "" {
		return errors.New("secret is required")
	}
	if strings.TrimSpace(payload.Code) == "" {
		return errors.New("code is required")
	}
	return nil
}

type totpConfirmResponse struct {
	RecoveryCodes []string `json:"recoveryCodes"`
}

// @id UserInspectTotp
// @summary Inspect two-factor elevation settings of the current user
// @description Reports whether the current user enabled two-factor elevation of access tokens and how many one-time recovery codes remain.
// @description **Access policy**: authenticated
// @tags users
// @security ApiKeyAuth
// @security jwt
// @produce json
// @success 200 {object} totpStatusResponse "Success"
// @failure 500 "Server error"
// @router /users/me/totp [get]
func (handler *Handler) userTotpInspect(w http.ResponseWriter, r *http.Request) *httperror.HandlerError {
	userID, handlerErr := handler.currentUserID(r)
	if handlerErr != nil {
		return handlerErr
	}

	user, handlerErr := handler.readUser(userID)
	if handlerErr != nil {
		return handlerErr
	}

	return response.JSON(w, totpStatusResponse{
		Enabled:                user.TotpEnabled,
		RecoveryCodesRemaining: len(user.TotpRecoveryCodes),
	})
}

// @id UserSetupTotp
// @summary Start enabling two-factor elevation of access tokens
// @description Returns a new TOTP shared secret (or validates the one supplied by the user) and the otpauth:// URI to show as a QR code.
// @description Finish by confirming a code with POST /users/me/totp/confirm.
// @description **Access policy**: authenticated
// @tags users
// @security jwt
// @accept json
// @produce json
// @param body body totpSetupPayload false "details"
// @success 200 {object} totpSetupResponse "Success"
// @failure 400 "Invalid request"
// @failure 500 "Server error"
// @router /users/me/totp/setup [post]
func (handler *Handler) userTotpSetup(w http.ResponseWriter, r *http.Request) *httperror.HandlerError {
	userID, handlerErr := handler.currentUserID(r)
	if handlerErr != nil {
		return handlerErr
	}

	var payload totpSetupPayload
	if err := request.DecodeAndValidateJSONPayload(r, &payload); err != nil {
		return httperror.BadRequest("Invalid request payload", err)
	}

	user, handlerErr := handler.readUser(userID)
	if handlerErr != nil {
		return handlerErr
	}
	if user.TotpEnabled {
		return httperror.BadRequest("Two-factor elevation is already enabled; disable it before setting it up again", errors.New("totp already enabled"))
	}

	var secret []byte
	if strings.TrimSpace(payload.Secret) == "" {
		generated, err := totp.GenerateSecret()
		if err != nil {
			return httperror.InternalServerError("Unable to generate a secret", err)
		}
		secret = generated
	} else {
		decoded, err := totp.DecodeSecret(payload.Secret)
		if err != nil {
			return httperror.BadRequest("Invalid secret", err)
		}
		secret = decoded
	}

	return response.JSON(w, totpSetupResponse{
		Secret: totp.EncodeSecret(secret),
		URI:    totp.KeyURI(totpIssuer, user.Username, secret),
	})
}

// @id UserConfirmTotp
// @summary Finish enabling two-factor elevation of access tokens
// @description Verifies a code generated from the secret returned by POST /users/me/totp/setup, enables two-factor elevation and returns one-time recovery codes.
// @description **Access policy**: authenticated
// @tags users
// @security jwt
// @accept json
// @produce json
// @param body body totpConfirmPayload true "details"
// @success 200 {object} totpConfirmResponse "Success"
// @failure 400 "Invalid request"
// @failure 403 "Invalid code"
// @failure 500 "Server error"
// @router /users/me/totp/confirm [post]
func (handler *Handler) userTotpConfirm(w http.ResponseWriter, r *http.Request) *httperror.HandlerError {
	userID, handlerErr := handler.currentUserID(r)
	if handlerErr != nil {
		return handlerErr
	}

	var payload totpConfirmPayload
	if err := request.DecodeAndValidateJSONPayload(r, &payload); err != nil {
		return httperror.BadRequest("Invalid request payload", err)
	}

	secret, err := totp.DecodeSecret(payload.Secret)
	if err != nil {
		return httperror.BadRequest("Invalid secret", err)
	}

	user, handlerErr := handler.readUser(userID)
	if handlerErr != nil {
		return handlerErr
	}
	if user.TotpEnabled {
		return httperror.BadRequest("Two-factor elevation is already enabled", errors.New("totp already enabled"))
	}

	step, ok := totp.Verify(secret, strings.TrimSpace(payload.Code), totpNow().UTC(), 1)
	if !ok {
		return httperror.Forbidden("Invalid code", errors.New("totp confirmation failed"))
	}

	codes, err := generateRecoveryCodes()
	if err != nil {
		return httperror.InternalServerError("Unable to generate recovery codes", err)
	}

	user.TotpEnabled = true
	user.TotpSecret = secret
	user.TotpLastUsedStep = step
	user.TotpRecoveryCodes = digestRecoveryCodes(codes)

	if err := handler.DataStore.User().Update(user.ID, user); err != nil {
		return httperror.InternalServerError("Unable to persist the user", err)
	}

	return response.JSON(w, totpConfirmResponse{RecoveryCodes: codes})
}

// @id UserDeleteTotp
// @summary Disable two-factor elevation of access tokens
// @description Disables two-factor elevation for the current user and deletes the stored secret and recovery codes.
// @description Running temporary elevations of the user's access tokens are not affected.
// @description **Access policy**: authenticated
// @tags users
// @security jwt
// @success 204 "Success"
// @failure 500 "Server error"
// @router /users/me/totp [delete]
func (handler *Handler) userTotpDelete(w http.ResponseWriter, r *http.Request) *httperror.HandlerError {
	userID, handlerErr := handler.currentUserID(r)
	if handlerErr != nil {
		return handlerErr
	}

	user, handlerErr := handler.readUser(userID)
	if handlerErr != nil {
		return handlerErr
	}

	if !user.TotpEnabled {
		return response.Empty(w)
	}

	user.TotpEnabled = false
	user.TotpSecret = nil
	user.TotpLastUsedStep = 0
	user.TotpRecoveryCodes = nil

	if err := handler.DataStore.User().Update(user.ID, user); err != nil {
		return httperror.InternalServerError("Unable to persist the user", err)
	}

	return response.Empty(w)
}

func (handler *Handler) currentUserID(r *http.Request) (portainer.UserID, *httperror.HandlerError) {
	tokenData, err := security.RetrieveTokenData(r)
	if err != nil {
		return 0, httperror.InternalServerError("Unable to retrieve user authentication token", err)
	}
	return tokenData.ID, nil
}

func (handler *Handler) readUser(userID portainer.UserID) (*portainer.User, *httperror.HandlerError) {
	user, err := handler.DataStore.User().Read(userID)
	if err != nil {
		return nil, httperror.InternalServerError("Unable to find the user inside the database", err)
	}
	return user, nil
}

func generateRecoveryCodes() ([]string, error) {
	codes := make([]string, recoveryCodeCount)
	for i := range codes {
		code, err := randomRecoveryCode()
		if err != nil {
			return nil, err
		}
		codes[i] = code
	}
	return codes, nil
}

func randomRecoveryCode() (string, error) {
	var sb strings.Builder
	for i := 0; i < recoveryCodeLength; i++ {
		index, err := rand.Int(rand.Reader, big.NewInt(int64(len(recoveryCodeAlphabet))))
		if err != nil {
			return "", err
		}
		sb.WriteByte(recoveryCodeAlphabet[index.Int64()])
	}
	return sb.String(), nil
}

// digestRecoveryCodes returns the SHA-256 digests used to store recovery codes; the codes themselves are not persisted.
func digestRecoveryCodes(codes []string) [][]byte {
	digests := make([][]byte, 0, len(codes))
	for _, code := range codes {
		digest := sha256.Sum256([]byte(normalizeRecoveryCode(code)))
		digests = append(digests, digest[:])
	}
	return digests
}

// normalizeRecoveryCode makes recovery code comparison case-insensitive and tolerant to separators.
func normalizeRecoveryCode(code string) string {
	return strings.NewReplacer(" ", "", "-", "").Replace(strings.ToLower(strings.TrimSpace(code)))
}

// consumeRecoveryCode removes the matching recovery code digest from the user's codes and reports whether one matched.
func consumeRecoveryCode(user *portainer.User, code string) bool {
	normalized := normalizeRecoveryCode(code)
	if normalized == "" {
		return false
	}

	digest := sha256.Sum256([]byte(normalized))
	for i, candidate := range user.TotpRecoveryCodes {
		if bytes.Equal(candidate, digest[:]) {
			user.TotpRecoveryCodes = append(user.TotpRecoveryCodes[:i], user.TotpRecoveryCodes[i+1:]...)
			return true
		}
	}
	return false
}
