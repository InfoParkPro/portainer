package security

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	portainer "github.com/portainer/portainer/api"
	"github.com/portainer/portainer/api/apikey"
	"github.com/portainer/portainer/api/dataservices"
	httperrors "github.com/portainer/portainer/api/http/errors"
	"github.com/portainer/portainer/pkg/featureflags"
	httperror "github.com/portainer/portainer/pkg/libhttp/error"
	"github.com/portainer/portainer/pkg/schedule"

	"github.com/pkg/errors"
	"github.com/rs/zerolog/log"
)

const apiKeyHeader = portainer.APIKeyHeader
const jwtTokenHeader = "Authorization"

// ContentSecurityPolicy is the Content-Security-Policy applied to Portainer responses.
// Styles allow 'unsafe-inline' because the UI and its libraries inject inline styles.
// Images allow any http(s) host because template, Helm chart and custom logos are user-configured URLs.
// base-uri is 'self' rather than 'none' because the UI sets <base href> at runtime to support --base-url.
const ContentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: https: http:; " +
	"font-src 'self' data:; " +
	"connect-src 'self'; " +
	"frame-src 'none'; " +
	"object-src 'none'; " +
	"base-uri 'self'; " +
	"form-action 'self'; " +
	"frame-ancestors 'none'"

// ReferrerPolicy is the Referrer-Policy applied to Portainer responses. It sends only the
// origin on cross-origin requests and nothing on HTTPS to HTTP downgrades.
const ReferrerPolicy = "strict-origin-when-cross-origin"

type (
	BouncerService interface {
		PublicAccess(http.Handler) http.Handler
		AdminAccess(http.Handler) http.Handler
		RestrictedAccess(http.Handler) http.Handler
		TeamLeaderAccess(http.Handler) http.Handler
		AuthenticatedAccess(http.Handler) http.Handler
		AuthenticatedAccessAllowingKubeconfig(http.Handler) http.Handler
		EdgeComputeOperation(http.Handler) http.Handler

		AuthorizedEndpointOperation(*http.Request, *portainer.Endpoint) error
		AuthorizedEndpointOperationTx(dataservices.DataStoreTx, *http.Request, *portainer.Endpoint) error
		AuthorizedEdgeEndpointOperation(*http.Request, *portainer.Endpoint) error
		CookieAuthLookup(*http.Request) (*portainer.TokenData, error)
		JWTAuthLookup(*http.Request) (*portainer.TokenData, error)
		TrustedEdgeEnvironmentAccess(dataservices.DataStoreTx, *portainer.Endpoint) error
		RevokeJWT(string)
		DisableCSP()
	}

	// RequestBouncer represents an entity that manages API request accesses
	RequestBouncer struct {
		dataStore     dataservices.DataStore
		jwtService    portainer.JWTService
		apiKeyService apikey.APIKeyService
		revokedJWT    sync.Map
		hsts          bool
		csp           bool
	}

	// RestrictedRequestContext is a data structure containing information
	// used in AuthenticatedAccess
	RestrictedRequestContext struct {
		IsAdmin         bool
		IsTeamLeader    bool
		UserID          portainer.UserID
		UserMemberships []portainer.TeamMembership
		User            *portainer.User
	}

	// tokenLookup looks up a token in the request
	tokenLookup func(*http.Request) (*portainer.ScopedTokenData, error)
)

// Scopes accepted by each family of routes. A kubeconfig token is only ever
// meant to drive kubectl against the Kubernetes environment proxy.
var (
	sessionTokenScopes    = []portainer.TokenScope{portainer.DefaultTokenScope}
	kubernetesProxyScopes = []portainer.TokenScope{portainer.DefaultTokenScope, portainer.KubeconfigTokenScope}
)

var (
	ErrInvalidKey = errors.New("Invalid API key")
	ErrRevokedJWT = errors.New("the JWT has been revoked")
)

// NewRequestBouncer initializes a new RequestBouncer
func NewRequestBouncer(ctx context.Context, dataStore dataservices.DataStore, jwtService portainer.JWTService, apiKeyService apikey.APIKeyService) *RequestBouncer {
	b := &RequestBouncer{
		dataStore:     dataStore,
		jwtService:    jwtService,
		apiKeyService: apiKeyService,
		hsts:          featureflags.IsEnabled("hsts"),
		csp:           true,
	}

	go schedule.RunOnInterval(ctx, time.Hour, b.cleanUpExpiredJWTPass, nil)

	return b
}

// DisableCSP disables Content Security Policy
func (bouncer *RequestBouncer) DisableCSP() {
	bouncer.csp = false
}

// PublicAccess defines a security check for public API endpoints.
// No authentication is required to access these endpoints.
func (bouncer *RequestBouncer) PublicAccess(h http.Handler) http.Handler {
	return MWSecureHeaders(h, bouncer.hsts, bouncer.csp)
}

// AdminAccess defines a security check for API endpoints that require an authorization check.
// Authentication is required to access these endpoints.
// The administrator role is required to use these endpoints.
// The request context will be enhanced with a RestrictedRequestContext object
// that might be used later to inside the API operation for extra authorization validation
// and resource filtering.
func (bouncer *RequestBouncer) AdminAccess(h http.Handler) http.Handler {
	h = bouncer.mwUpgradeToRestrictedRequest(h)
	h = bouncer.mwCheckPortainerAuthorizations(h, true)
	h = bouncer.mwAuthenticatedUser(h, sessionTokenScopes)

	return h
}

// RestrictedAccess defines a security check for restricted API endpoints.
// Authentication is required to access these endpoints.
// The request context will be enhanced with a RestrictedRequestContext object
// that might be used later to inside the API operation for extra authorization validation
// and resource filtering.
func (bouncer *RequestBouncer) RestrictedAccess(h http.Handler) http.Handler {
	h = bouncer.mwUpgradeToRestrictedRequest(h)
	h = bouncer.mwCheckPortainerAuthorizations(h, false)
	h = bouncer.mwAuthenticatedUser(h, sessionTokenScopes)

	return h
}

// TeamLeaderAccess defines a security check for APIs require team leader privilege
//
// Bouncer operations are applied backwards:
//   - Parse the JWT from the request and stored in context, user has to be authenticated
//   - Upgrade to the restricted request
//   - User is admin or team leader
func (bouncer *RequestBouncer) TeamLeaderAccess(h http.Handler) http.Handler {
	h = bouncer.mwIsTeamLeader(h)
	h = bouncer.mwUpgradeToRestrictedRequest(h)
	h = bouncer.mwAuthenticatedUser(h, sessionTokenScopes)

	return h
}

// AuthenticatedAccess defines a security check for restricted API endpoints.
// Authentication is required to access these endpoints.
// The request context will be enhanced with a RestrictedRequestContext object
// that might be used later to inside the API operation for extra authorization validation
// and resource filtering.
func (bouncer *RequestBouncer) AuthenticatedAccess(h http.Handler) http.Handler {
	h = bouncer.mwUpgradeToRestrictedRequest(h)
	h = bouncer.mwAuthenticatedUser(h, sessionTokenScopes)

	return h
}

// AuthenticatedAccessAllowingKubeconfig is AuthenticatedAccess for the Kubernetes environment proxy,
// which also accepts the kubeconfig-scoped tokens handed out to kubectl users.
func (bouncer *RequestBouncer) AuthenticatedAccessAllowingKubeconfig(h http.Handler) http.Handler {
	h = bouncer.mwUpgradeToRestrictedRequest(h)
	h = bouncer.mwAuthenticatedUser(h, kubernetesProxyScopes)

	return h
}

// AuthorizedEndpointOperation retrieves the JWT token from the request context and verifies
// that the user can access the specified environment(endpoint).
// An error is returned when access to the environments(endpoints) is denied or if the user do not have the required
// authorization to execute the operation.
func (bouncer *RequestBouncer) AuthorizedEndpointOperation(r *http.Request, endpoint *portainer.Endpoint) error {
	return bouncer.AuthorizedEndpointOperationTx(bouncer.dataStore, r, endpoint)
}

// AuthorizedEndpointOperationTx is AuthorizedEndpointOperation using the given transaction
func (bouncer *RequestBouncer) AuthorizedEndpointOperationTx(tx dataservices.DataStoreTx, r *http.Request, endpoint *portainer.Endpoint) error {
	tokenData, err := RetrieveTokenData(r)
	if err != nil {
		return err
	}

	if err := authorizedTokenEndpoint(r, endpoint.ID); err != nil {
		return err
	}

	if tokenData.Role == portainer.AdministratorRole {
		return nil
	}

	memberships, err := tx.TeamMembership().TeamMembershipsByUserID(tokenData.ID)
	if err != nil {
		return err
	}

	group, err := tx.EndpointGroup().Read(endpoint.GroupID)
	if err != nil {
		return err
	}

	if !AuthorizedEndpointAccess(endpoint, group, tokenData.ID, memberships) {
		return httperrors.ErrEndpointAccessDenied
	}

	return nil
}

// AuthorizedEdgeEndpointOperation verifies that the request was received from a valid Edge environment(endpoint)
func (bouncer *RequestBouncer) AuthorizedEdgeEndpointOperation(r *http.Request, endpoint *portainer.Endpoint) error {
	if endpoint.Type != portainer.EdgeAgentOnKubernetesEnvironment && endpoint.Type != portainer.EdgeAgentOnDockerEnvironment {
		return errors.New("Invalid environment type")
	}

	edgeIdentifier := r.Header.Get(portainer.PortainerAgentEdgeIDHeader)
	if edgeIdentifier == "" {
		return errors.New("missing Edge identifier")
	}

	if endpoint.EdgeID != edgeIdentifier {
		return errors.New("invalid Edge identifier")
	}

	return nil
}

// TrustedEdgeEnvironmentAccess defines a security check for Edge environments, checks if
// the request is coming from a trusted Edge environment
func (bouncer *RequestBouncer) TrustedEdgeEnvironmentAccess(tx dataservices.DataStoreTx, endpoint *portainer.Endpoint) error {
	if endpoint.UserTrusted {
		return nil
	}

	settings, err := tx.Settings().Settings()
	if err != nil {
		return errors.WithMessage(err, "could not retrieve the settings")
	}

	if !settings.TrustOnFirstConnect {
		return errors.New("the device has not been trusted yet")
	}

	return nil
}

// authorizedTokenEndpoint verifies that the token itself may reach the environment,
// which a kubeconfig token may only do for the environment it was issued for.
func authorizedTokenEndpoint(r *http.Request, endpointID portainer.EndpointID) error {
	tokenData, err := RetrieveScopedTokenData(r)
	if err != nil || tokenData.EndpointID == portainer.UnscopedToken {
		return nil
	}

	if tokenData.EndpointID != endpointID {
		return httperrors.ErrEndpointAccessDenied
	}

	return nil
}

func unwrapTokenData(tokenData *portainer.ScopedTokenData, err error) (*portainer.TokenData, error) {
	if err != nil || tokenData == nil {
		return nil, err
	}

	return tokenData.TokenData, nil
}

// mwAuthenticatedUser authenticates a request by
// - adding a secure handlers to the response
// - authenticating the request with a valid token
func (bouncer *RequestBouncer) mwAuthenticatedUser(h http.Handler, allowedScopes []portainer.TokenScope) http.Handler {
	h = bouncer.mwCheckAPIKeyAccessPreset(h)
	h = bouncer.mwAuthenticateFirst([]tokenLookup{
		bouncer.apiKeyLookup,
		bouncer.cookieAuthLookup,
		bouncer.jwtAuthLookup,
	}, h, allowedScopes)
	h = MWSecureHeaders(h, bouncer.hsts, bouncer.csp)

	return h
}

func (bouncer *RequestBouncer) mwCheckAPIKeyAccessPreset(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenData, err := RetrieveTokenData(r)
		if err != nil {
			httperror.WriteError(w, http.StatusForbidden, "Access denied", httperrors.ErrUnauthorized)
			return
		}

		if tokenData.APIKeyID != 0 {
			if !apiKeyAccessPresetAllows(tokenData.APIKeyAccessPreset, r.Method, r.URL.Path) {
				httperror.WriteError(w, http.StatusForbidden, apiKeyAccessDeniedMessage(tokenData.APIKeyAccessPreset), httperrors.ErrUnauthorized)
				return
			}

			// A token that only reached manage through a temporary elevation must not be
			// able to turn the elevation into a permanent one (new keys, user roles, two-factor settings).
			if tokenData.APIKeyAccessPreset == portainer.APIKeyAccessPresetManage && isAPIKeyPersistenceRequest(r.Method, r.URL.Path) {
				apiKey, err := bouncer.apiKeyService.GetAPIKey(tokenData.APIKeyID)
				if err != nil || apiKey.AccessPreset != portainer.APIKeyAccessPresetManage {
					httperror.WriteError(w, http.StatusForbidden, "Access denied: an access token elevated temporarily to manage cannot manage users, access tokens or two-factor settings", httperrors.ErrUnauthorized)
					return
				}
			}
		}

		next.ServeHTTP(w, r)
	})
}

// apiKeyAccessDeniedMessage explains a preset denial, including the way out for agents:
// the token owner can temporarily elevate the token to manage.
func apiKeyAccessDeniedMessage(preset portainer.APIKeyAccessPreset) string {
	if preset == portainer.APIKeyAccessPresetDisabled {
		return "Access denied: this access token is disabled"
	}

	return fmt.Sprintf(
		"Access denied: the %q access preset of this access token does not allow this request. Ask the token owner to temporarily elevate it to \"manage\": Account → Access tokens, or POST /api/users/me/tokens/{keyID}/elevation with a two-factor code",
		preset,
	)
}

// apiUserPathMatches matches /users/{id} paths (numeric or "me" id) with the given suffix segments.
var (
	apiUserTokensPath     = regexp.MustCompile(`^/users/[^/]+/tokens$`)
	apiUserTokenPath      = regexp.MustCompile(`^/users/[^/]+/tokens/[^/]+$`)
	apiUserPath           = regexp.MustCompile(`^/users/[^/]+$`)
	apiUserTotpPathPrefix = "/users/me/totp"
)

// isAPIKeyPersistenceRequest reports whether a mutating request could make a temporary elevation
// permanent or give the token two-factor control: creating or editing users, access tokens and
// two-factor elevation settings.
func isAPIKeyPersistenceRequest(method string, path string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}

	normalizedPath := normalizeAPIPath(path)

	switch method {
	case http.MethodPost:
		return normalizedPath == "/users" || apiUserTokensPath.MatchString(normalizedPath) || strings.HasPrefix(normalizedPath, apiUserTotpPathPrefix)
	case http.MethodPut:
		return apiUserPath.MatchString(normalizedPath) || apiUserTokenPath.MatchString(normalizedPath)
	case http.MethodDelete:
		return strings.HasPrefix(normalizedPath, apiUserTotpPathPrefix)
	}

	return false
}

func apiKeyAccessPresetAllows(preset portainer.APIKeyAccessPreset, method string, path string) bool {
	switch preset {
	case "", portainer.APIKeyAccessPresetManage:
		return true
	case portainer.APIKeyAccessPresetDisabled:
		return false
	case portainer.APIKeyAccessPresetReadOnly:
		return isReadOnlyAPIKeyRequest(method, path) || isAccessTokenElevationRequest(method, path) || isAPIKeyMCPRequest(method, path)
	case portainer.APIKeyAccessPresetPower:
		return isReadOnlyAPIKeyRequest(method, path) || isPowerAPIKeyRequest(method, path) || isAccessTokenElevationRequest(method, path) || isAPIKeyMCPRequest(method, path)
	default:
		return false
	}
}

// isAccessTokenElevationRequest matches the endpoint an access token uses to elevate itself with a
// two-factor code; it is allowed for every active preset.
func isAccessTokenElevationRequest(method string, path string) bool {
	return method == http.MethodPost && apiAccessTokenElevationPath.MatchString(normalizeAPIPath(path))
}

var apiAccessTokenElevationPath = regexp.MustCompile(`^/users/me/tokens/[^/]+/elevation$`)

// isAPIKeyMCPRequest matches the MCP endpoint. It is reachable with every active preset because
// each tool is executed as a REST request through the bouncer, where the preset is enforced again.
func isAPIKeyMCPRequest(method string, path string) bool {
	return method != http.MethodConnect && normalizeAPIPath(path) == "/mcp"
}

func isReadOnlyAPIKeyRequest(method string, path string) bool {
	if strings.HasPrefix(normalizeAPIPath(path), "/websocket/") {
		return false
	}

	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

func isPowerAPIKeyRequest(method string, path string) bool {
	normalizedPath := normalizeAPIPath(path)

	if method == http.MethodPut && isServiceForceUpdateAPIKeyRequest(normalizedPath) {
		return true
	}

	if method == http.MethodGet && normalizedPath == "/websocket/exec" {
		return true
	}

	if method != http.MethodPost {
		return false
	}

	if isContainerExecCreateAPIKeyRequest(normalizedPath) {
		return true
	}

	if isExecInstanceAPIKeyRequest(normalizedPath) {
		return true
	}

	if isStackForceUpdateAPIKeyRequest(normalizedPath) {
		return true
	}

	if strings.HasPrefix(normalizedPath, "/stacks/") && (strings.HasSuffix(normalizedPath, "/start") || strings.HasSuffix(normalizedPath, "/stop")) {
		return true
	}

	containerAction := strings.HasSuffix(normalizedPath, "/start") ||
		strings.HasSuffix(normalizedPath, "/stop") ||
		strings.HasSuffix(normalizedPath, "/restart") ||
		strings.HasSuffix(normalizedPath, "/kill") ||
		strings.HasSuffix(normalizedPath, "/pause") ||
		strings.HasSuffix(normalizedPath, "/unpause")

	return containerAction &&
		strings.Contains(normalizedPath, "/docker/") &&
		strings.Contains(normalizedPath, "/containers/")
}

func isServiceForceUpdateAPIKeyRequest(path string) bool {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	return len(parts) == 3 && parts[0] == "endpoints" && parts[2] == "forceupdateservice"
}

// isStackForceUpdateAPIKeyRequest matches POST /stacks/{id}/forceupdate, which
// redeploys the stored stack definition with image pull and cannot change it.
func isStackForceUpdateAPIKeyRequest(path string) bool {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	return len(parts) == 3 && parts[0] == "stacks" && parts[2] == "forceupdate"
}

// dockerProxySegments returns the path segments after the docker marker for
// the docker proxy path shapes, or false when the path is not a docker proxy
// path. By the time proxied requests reach the preset middleware the
// /api/endpoints prefix is already stripped, so the middleware sees shapes
// like /{id}/docker/...; keep matching the older /endpoints/{id}/docker/...
// and /{id}/agent/docker/... forms as well.
func dockerProxySegments(path string) ([]string, bool) {
	parts := strings.Split(strings.Trim(path, "/"), "/")

	dockerIdx := -1
	for i, part := range parts {
		if part == "docker" {
			dockerIdx = i
			break
		}
	}
	if dockerIdx < 1 {
		return nil, false
	}

	before := parts[:dockerIdx]
	switch {
	case len(before) == 1: // /{id}/docker/...
	case len(before) == 2 && before[0] == "endpoints": // /endpoints/{id}/docker/...
	case len(before) == 2 && before[1] == "agent": // /{id}/agent/docker/...
	default:
		return nil, false
	}

	return parts[dockerIdx+1:], true
}

func isContainerExecCreateAPIKeyRequest(path string) bool {
	rest, ok := dockerProxySegments(path)
	if !ok {
		return false
	}
	if len(rest) == 4 && strings.HasPrefix(rest[0], "v") {
		rest = rest[1:]
	}
	return len(rest) == 3 && rest[0] == "containers" && rest[2] == "exec"
}

func isExecInstanceAPIKeyRequest(path string) bool {
	rest, ok := dockerProxySegments(path)
	if !ok {
		return false
	}
	if len(rest) == 4 && strings.HasPrefix(rest[0], "v") {
		rest = rest[1:]
	}
	return len(rest) == 3 && rest[0] == "exec" && (rest[2] == "start" || rest[2] == "resize")
}

func normalizeAPIPath(path string) string {
	normalizedPath := strings.TrimSuffix(path, "/")
	if strings.HasPrefix(normalizedPath, "/api/") {
		normalizedPath = strings.TrimPrefix(normalizedPath, "/api")
	}

	return normalizedPath
}

// mwCheckPortainerAuthorizations will verify that the user has the required authorization to access
// a specific API environment(endpoint).
// If the administratorOnly flag is specified, this will prevent non-admin
// users from accessing the environment(endpoint).
func (bouncer *RequestBouncer) mwCheckPortainerAuthorizations(next http.Handler, administratorOnly bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenData, err := RetrieveTokenData(r)
		if err != nil {
			httperror.WriteError(w, http.StatusForbidden, "Access denied", httperrors.ErrUnauthorized)
			return
		}

		if tokenData.Role == portainer.AdministratorRole {
			next.ServeHTTP(w, r)
			return
		}

		if administratorOnly {
			httperror.WriteError(w, http.StatusForbidden, "Access denied", httperrors.ErrUnauthorized)
			return
		}

		if ok, err := bouncer.dataStore.User().Exists(tokenData.ID); !ok {
			httperror.WriteError(w, http.StatusUnauthorized, "Unauthorized", httperrors.ErrUnauthorized)
			return
		} else if err != nil {
			httperror.WriteError(w, http.StatusInternalServerError, "Unable to retrieve user details from the database", err)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// mwUpgradeToRestrictedRequest will enhance the current request with
// a new RestrictedRequestContext object.
func (bouncer *RequestBouncer) mwUpgradeToRestrictedRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenData, err := RetrieveTokenData(r)
		if err != nil {
			httperror.WriteError(w, http.StatusForbidden, "Access denied", httperrors.ErrResourceAccessDenied)
			return
		}

		requestContext, err := newRestrictedContextRequest(bouncer.dataStore, tokenData.ID, tokenData.Role)
		if err != nil {
			httperror.WriteError(w, http.StatusInternalServerError, "Unable to create restricted request context ", err)
			return
		}

		ctx := StoreRestrictedRequestContext(r, requestContext)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// mwIsTeamLeader will verify that the user is an admin or a team leader
func (bouncer *RequestBouncer) mwIsTeamLeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		securityContext, err := RetrieveRestrictedRequestContext(r)
		if err != nil {
			httperror.WriteError(w, http.StatusInternalServerError, "Unable to retrieve restricted request context ", err)
			return
		}

		if !securityContext.IsAdmin && !securityContext.IsTeamLeader {
			httperror.WriteError(w, http.StatusForbidden, "Access denied", httperrors.ErrUnauthorized)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// mwAuthenticateFirst authenticates a request an auth token.
// A result of a first succeeded token lookup would be used for the authentication.
func (bouncer *RequestBouncer) mwAuthenticateFirst(tokenLookups []tokenLookup, next http.Handler, allowedScopes []portainer.TokenScope) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, hasAPIKey := extractAPIKey(r)
		_, hasBearerToken := extractBearerToken(r)
		if hasAPIKey && hasBearerToken {
			httperror.WriteError(w, http.StatusUnauthorized, "API key and auth header are not allowed at the same time", httperrors.ErrUnauthorized)

			return
		}

		var token *portainer.ScopedTokenData

		for _, lookup := range tokenLookups {
			resultToken, err := lookup(r)
			if err != nil {
				httperror.WriteError(w, http.StatusUnauthorized, "Invalid JWT token", httperrors.ErrUnauthorized)

				return
			}

			if resultToken != nil {
				token = resultToken

				break
			}
		}

		if token == nil {
			httperror.WriteError(w, http.StatusUnauthorized, "A valid authorization token is missing", httperrors.ErrUnauthorized)

			return
		}

		if ok, _ := bouncer.dataStore.User().Exists(token.ID); !ok {
			httperror.WriteError(w, http.StatusUnauthorized, "The authorization token is invalid", httperrors.ErrUnauthorized)

			return
		}

		if !slices.Contains(allowedScopes, token.Scope) {
			httperror.WriteError(w, http.StatusForbidden, "Access denied", ErrTokenScopeNotAllowed)

			return
		}

		ctx := StoreTokenData(r, token.TokenData)
		ctx = StoreScopedTokenData(ctx, token)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// CookieAuthLookup looks up a valid cookie in the request.
func (bouncer *RequestBouncer) CookieAuthLookup(r *http.Request) (*portainer.TokenData, error) {
	return unwrapTokenData(bouncer.cookieAuthLookup(r))
}

func (bouncer *RequestBouncer) cookieAuthLookup(r *http.Request) (*portainer.ScopedTokenData, error) {
	// get token from the Authorization header or query parameter
	token, err := extractKeyFromCookie(r)
	if err != nil {
		return nil, nil
	}

	tokenData, jti, _, err := bouncer.jwtService.ParseAndVerifyToken(token)
	if err != nil {
		return nil, err
	}

	if _, ok := bouncer.revokedJWT.Load(jti); ok {
		return nil, ErrRevokedJWT
	}

	return tokenData, nil
}

// JWTAuthLookup looks up a valid bearer in the request.
func (bouncer *RequestBouncer) JWTAuthLookup(r *http.Request) (*portainer.TokenData, error) {
	return unwrapTokenData(bouncer.jwtAuthLookup(r))
}

func (bouncer *RequestBouncer) jwtAuthLookup(r *http.Request) (*portainer.ScopedTokenData, error) {
	// get token from the Authorization header or query parameter
	token, ok := extractBearerToken(r)
	if !ok {
		return nil, nil
	}

	tokenData, jti, _, err := bouncer.jwtService.ParseAndVerifyToken(token)
	if err != nil {
		return nil, err
	}

	if _, ok := bouncer.revokedJWT.Load(jti); ok {
		return nil, ErrRevokedJWT
	}

	return tokenData, nil
}

func (bouncer *RequestBouncer) RevokeJWT(token string) {
	_, jti, exp, err := bouncer.jwtService.ParseAndVerifyToken(token)
	if err != nil {
		return
	}

	bouncer.revokedJWT.Store(jti, exp)
}

func (bouncer *RequestBouncer) cleanUpExpiredJWTPass() {
	bouncer.revokedJWT.Range(func(key, value any) bool {
		if t := value.(time.Time); t.IsZero() {
			return true
		} else if time.Now().After(t) {
			bouncer.revokedJWT.Delete(key)
		}

		return true
	})
}

// apiKeyLookup looks up an verifies an api-key by:
// - computing the digest of the raw api-key
// - verifying it exists in cache/database
// - matching the key to a user (ID, Role)
// If the key is valid/verified, the last updated time of the key is updated.
// Successful verification of the key will return a TokenData object - since the downstream handlers
// utilise the token injected in the request context.
func (bouncer *RequestBouncer) apiKeyLookup(r *http.Request) (*portainer.ScopedTokenData, error) {
	rawAPIKey, ok := extractAPIKey(r)
	if !ok {
		return nil, nil
	}

	digest := bouncer.apiKeyService.HashRaw(rawAPIKey)

	user, apiKey, err := bouncer.apiKeyService.GetDigestUserAndKey(digest)
	if err != nil {
		return nil, ErrInvalidKey
	}

	tokenData := &portainer.ScopedTokenData{
		TokenData: &portainer.TokenData{
			ID:                 user.ID,
			Username:           user.Username,
			Role:               user.Role,
			APIKeyID:           apiKey.ID,
			APIKeyAccessPreset: apiKey.EffectiveAccessPreset(time.Now().UTC().Unix()),
		},
		Scope: portainer.DefaultTokenScope,
	}
	if _, _, err := bouncer.jwtService.GenerateToken(tokenData.TokenData); err != nil {
		log.Debug().Err(err).Msg("Failed to generate token")
		return nil, errors.New("failed to generate token")
	}

	if now := time.Now().UTC().Unix(); now-apiKey.LastUsed > 60 { // [seconds]
		// update the last used time of the key
		apiKey.LastUsed = now
		_ = bouncer.apiKeyService.UpdateAPIKey(&apiKey)
	}

	return tokenData, nil
}

// extractBearerToken extracts the Bearer token from the Authorization header and returns the token.
func extractBearerToken(r *http.Request) (string, bool) {
	tokens, ok := r.Header[jwtTokenHeader]
	if !ok || len(tokens) == 0 {
		return "", false
	}

	token := tokens[0]
	token = strings.TrimPrefix(token, "Bearer ")

	return token, true
}

// AddAuthCookie adds the jwt token to the response cookie.
func AddAuthCookie(w http.ResponseWriter, token string, expirationTime time.Time, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     portainer.AuthCookieKey,
		Value:    token,
		Path:     "/",
		Expires:  expirationTime,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
	})
}

// RemoveAuthCookie removes the jwt token from the response cookie.
func RemoveAuthCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     portainer.AuthCookieKey,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		MaxAge:   -1,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
	})
}

// extractKeyFromCookie extracts the jwt token from the cookie.
func extractKeyFromCookie(r *http.Request) (string, error) {
	cookie, err := r.Cookie(portainer.AuthCookieKey)
	if err != nil {
		return "", err
	}

	return cookie.Value, nil
}

// extractAPIKey extracts the api key from the X-API-KEY request header.
func extractAPIKey(r *http.Request) (string, bool) {
	apiKey := r.Header.Get(apiKeyHeader)
	if apiKey != "" {
		return apiKey, true
	}

	return "", false
}

// MWSecureHeaders provides secure headers middleware for handlers.
func MWSecureHeaders(next http.Handler, hsts, csp bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hsts {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000") // 365 days
		}

		if csp {
			w.Header().Set("Content-Security-Policy", ContentSecurityPolicy)
		}

		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", ReferrerPolicy)
		next.ServeHTTP(w, r)
	})
}

func newRestrictedContextRequest(tx dataservices.DataStoreTx, userID portainer.UserID, userRole portainer.UserRole) (*RestrictedRequestContext, error) {
	user, err := tx.User().Read(userID)
	if err != nil {
		return nil, err
	}

	if userRole == portainer.AdministratorRole {
		return &RestrictedRequestContext{
			IsAdmin: true,
			UserID:  userID,
			User:    user,
		}, nil
	}

	memberships, err := tx.TeamMembership().TeamMembershipsByUserID(userID)
	if err != nil {
		return nil, err
	}

	isTeamLeader := slices.ContainsFunc(memberships, func(m portainer.TeamMembership) bool {
		return m.Role == portainer.TeamLeader
	})

	return &RestrictedRequestContext{
		IsAdmin:         false,
		UserID:          userID,
		IsTeamLeader:    isTeamLeader,
		UserMemberships: memberships,
		User:            user,
	}, nil
}

// EdgeComputeOperation defines a restricted edge compute operation.
// Use of this operation will only be authorized if edgeCompute is enabled in settings
func (bouncer *RequestBouncer) EdgeComputeOperation(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		settings, err := bouncer.dataStore.Settings().Settings()
		if err != nil {
			httperror.WriteError(w, http.StatusServiceUnavailable, "Unable to retrieve settings", err)

			return
		}

		if !settings.EnableEdgeComputeFeatures {
			httperror.WriteError(w, http.StatusServiceUnavailable, "Edge compute features are disabled", errors.New("Edge compute features are disabled"))

			return
		}

		next.ServeHTTP(w, r)
	})
}
