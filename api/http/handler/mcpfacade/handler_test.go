package mcpfacade_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
	portainer "github.com/portainer/portainer/api"
	"github.com/portainer/portainer/api/apikey"
	"github.com/portainer/portainer/api/datastore"
	"github.com/portainer/portainer/api/http/handler"
	"github.com/portainer/portainer/api/http/handler/endpointproxy"
	"github.com/portainer/portainer/api/http/handler/endpoints"
	"github.com/portainer/portainer/api/http/handler/mcpfacade"
	"github.com/portainer/portainer/api/http/handler/stacks"
	"github.com/portainer/portainer/api/http/handler/users"
	"github.com/portainer/portainer/api/http/security"
	"github.com/portainer/portainer/api/internal/testhelpers"
	"github.com/portainer/portainer/api/internal/totp"
	"github.com/portainer/portainer/api/jwt"
	"github.com/portainer/portainer/api/pendingactions"
	"github.com/stretchr/testify/require"
)

type fixture struct {
	url       string
	store     *datastore.Store
	apiKeys   apikey.APIKeyService
	jwt       *jwt.Service
	rawKey    func(t *testing.T, user portainer.User, description string) (string, *portainer.APIKey)
	adminUser portainer.User
}

func newFixture(t *testing.T) *fixture {
	t.Helper()

	_, store := datastore.MustNewTestStore(t, true, true)
	admin := &portainer.User{ID: 2, Username: "admin", Role: portainer.AdministratorRole}
	require.NoError(t, store.User().Create(admin))
	require.NoError(t, store.Endpoint().Create(&portainer.Endpoint{ID: 1, Name: "primary", Type: portainer.DockerEnvironment}))
	require.NoError(t, store.Endpoint().Create(&portainer.Endpoint{ID: 2, Name: "secondary", Type: portainer.DockerEnvironment}))

	jwtService, err := jwt.NewService("1h", store)
	require.NoError(t, err)
	apiKeys := apikey.NewAPIKeyService(store.APIKeyRepository(), store.User())
	bouncer := security.NewRequestBouncer(t.Context(), store, jwtService, apiKeys)

	root := &handler.Handler{}
	_ = root
	mcpHandler := mcpfacade.NewHandler(bouncer)
	mcpHandler.SetRouter(func() http.Handler { return root })

	usersHandler := users.NewHandler(bouncer, security.NewRateLimiter(1000, time.Second, time.Hour, nil), apiKeys, security.NewPasswordStrengthChecker(store.SettingsService))
	usersHandler.DataStore = store
	endpointsHandler := endpoints.NewHandler(bouncer)
	endpointsHandler.DataStore = store
	endpointsHandler.ComposeStackManager = testhelpers.NewComposeStackManager()
	endpointsHandler.PendingActionsService = pendingactions.NewService(store, nil)
	root.MCPHandler = mcpHandler
	root.UserHandler = usersHandler
	root.EndpointHandler = endpointsHandler
	// the test store has no Docker daemon: stand in for the Docker proxy
	proxyHandler := endpointproxy.NewHandler(bouncer)
	proxyHandler.DataStore = store
	proxyHandler.Router = mux.NewRouter()
	proxyHandler.PathPrefix("/").Handler(bouncer.AuthenticatedAccess(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"Unable to proxy request","details":"stub docker proxy"}`))
	})))
	root.EndpointProxyHandler = proxyHandler
	// and for the stacks API: only the bouncer matters here
	stacksHandler := stacks.NewHandler(bouncer, nil)
	stacksHandler.Router = mux.NewRouter()
	stacksHandler.PathPrefix("/").Handler(bouncer.AuthenticatedAccess(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"stub stacks api"}`))
	})))
	root.StackHandler = stacksHandler

	server := httptest.NewServer(root)
	t.Cleanup(server.Close)

	return &fixture{
		url:     server.URL,
		store:   store,
		apiKeys: apiKeys,
		jwt:     jwtService,
		rawKey: func(t *testing.T, user portainer.User, description string) (string, *portainer.APIKey) {
			raw, key, err := apiKeys.GenerateApiKey(user, description)
			require.NoError(t, err)
			return raw, key
		},
		adminUser: *admin,
	}
}

type headerTransport struct {
	headers map[string]string
	base    http.RoundTripper
}

func (transport headerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	for name, value := range transport.headers {
		request.Header.Set(name, value)
	}
	return transport.base.RoundTrip(request)
}

// connect opens an MCP session authenticated with the given headers.
func (f *fixture) connect(t *testing.T, headers map[string]string) *mcp.ClientSession {
	t.Helper()

	transport := &mcp.StreamableClientTransport{
		Endpoint:   f.url + "/api/mcp",
		HTTPClient: &http.Client{Transport: headerTransport{headers: headers, base: http.DefaultTransport}},
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0"}, nil)
	session, err := client.Connect(t.Context(), transport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func (f *fixture) apiKeyHeaders(t *testing.T, preset portainer.APIKeyAccessPreset) (map[string]string, *portainer.APIKey) {
	t.Helper()

	raw, key := f.rawKey(t, f.adminUser, string(preset)+"-key")
	key.AccessPreset = preset
	require.NoError(t, f.apiKeys.UpdateAPIKey(key))
	return map[string]string{portainer.APIKeyHeader: raw}, key
}

func callTool(t *testing.T, session *mcp.ClientSession, name string, args any) (*mcp.CallToolResult, string) {
	t.Helper()

	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	require.NoError(t, err)

	var text string
	for _, content := range result.Content {
		if tc, ok := content.(*mcp.TextContent); ok {
			text += tc.Text
		}
	}
	return result, text
}

func toolNames(t *testing.T, session *mcp.ClientSession) []string {
	t.Helper()

	list, err := session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	names := make([]string, 0, len(list.Tools))
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func Test_tools(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	headers, _ := f.apiKeyHeaders(t, portainer.APIKeyAccessPresetManage)
	session := f.connect(t, headers)

	require.ElementsMatch(t, []string{
		"list_environments", "select_environment", "current_key", "elevate_token",
		"list_containers", "container_action", "get_container_logs", "exec_in_container",
		"list_stacks", "get_stack_file", "deploy_compose_stack", "stack_status", "stack_action", "delete_stack",
		"list_services", "update_service_image",
	}, toolNames(t, session))

	list, err := session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	for _, tool := range list.Tools {
		switch tool.Name {
		case "elevate_token":
			schema, err := json.Marshal(tool.InputSchema)
			require.NoError(t, err)
			require.Contains(t, string(schema), "30m or 1h")
		case "container_action":
			schema, err := json.Marshal(tool.InputSchema)
			require.NoError(t, err)
			require.Contains(t, string(schema), `"endpoint_id"`)
		}
	}

	result, text := callTool(t, session, "list_environments", nil)
	require.False(t, result.IsError, text)
	require.JSONEq(t, `[{"id":1,"name":"primary","status":0,"type":1},{"id":2,"name":"secondary","status":0,"type":1}]`, text)
}

func Test_selectEnvironmentIsKeptPerSession(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	headers, _ := f.apiKeyHeaders(t, portainer.APIKeyAccessPresetManage)

	first := f.connect(t, headers)
	_, text := callTool(t, first, "select_environment", map[string]any{"environment_id": 1})
	require.Contains(t, text, "Selected environment 1 (primary)")

	// the docker proxy of the fake endpoint fails, but the request got past endpoint resolution
	_, text = callTool(t, first, "list_containers", nil)
	require.NotContains(t, text, "no environment selected", text)

	_, text = callTool(t, first, "select_environment", map[string]any{"environment_id": 42})
	require.Contains(t, text, "HTTP 404", "unknown environments are reported")

	// another session of the same user starts without a selection
	second := f.connect(t, headers)
	_, text = callTool(t, second, "list_containers", nil)
	require.Contains(t, text, "no environment selected", text)
	require.Contains(t, text, "select_environment")

	// an explicit endpoint_id works without a selection
	_, text = callTool(t, second, "list_containers", map[string]any{"endpoint_id": 1})
	require.NotContains(t, text, "no environment selected", text)
}

func Test_accessPresetIsEnforcedPerTool(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	headers, _ := f.apiKeyHeaders(t, portainer.APIKeyAccessPresetReadOnly)
	session := f.connect(t, headers)

	result, text := callTool(t, session, "current_key", nil)
	require.False(t, result.IsError, text)
	require.Contains(t, text, `"accessPreset":"read_only"`)

	// read tools work
	result, _ = callTool(t, session, "list_environments", nil)
	require.False(t, result.IsError)

	// mutating tools are refused by the bouncer of the internal REST call, with the hint
	result, text = callTool(t, session, "container_action", map[string]any{"endpoint_id": 1, "container": "web", "action": "restart"})
	require.True(t, result.IsError)
	require.Contains(t, text, `"read_only" access preset`)
	require.Contains(t, text, "/api/users/me/tokens/{keyID}/elevation")

	result, text = callTool(t, session, "deploy_compose_stack", map[string]any{"endpoint_id": 1, "name": "x", "compose_file": "services: {}"})
	require.True(t, result.IsError)
	require.Contains(t, text, "HTTP 403")
	require.Contains(t, text, `"read_only" access preset`)
}

func Test_elevateToken(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	secret, err := totp.GenerateSecret()
	require.NoError(t, err)
	user, err := f.store.User().Read(f.adminUser.ID)
	require.NoError(t, err)
	user.TotpEnabled = true
	user.TotpSecret = secret
	require.NoError(t, f.store.User().Update(user.ID, user))

	headers, _ := f.apiKeyHeaders(t, portainer.APIKeyAccessPresetPower)
	session := f.connect(t, headers)

	result, text := callTool(t, session, "elevate_token", map[string]any{"code": totp.Code(secret, time.Now()), "duration": "30m"})
	require.False(t, result.IsError, text)
	require.Contains(t, text, `"effectiveAccessPreset":"manage"`)

	_, text = callTool(t, session, "current_key", nil)
	require.Contains(t, text, `"accessPreset":"power"`)
	require.Contains(t, text, `"effectiveAccessPreset":"manage"`)

	// the same call that was refused before now passes the preset check of the internal request
	result, text = callTool(t, session, "container_action", map[string]any{"endpoint_id": 1, "container": "web", "action": "restart"})
	require.True(t, result.IsError, "the fake endpoint has no Docker daemon")
	require.NotContains(t, text, "access preset")

	result, text = callTool(t, session, "elevate_token", map[string]any{"code": "000000", "duration": "4h"})
	require.True(t, result.IsError)
	require.Contains(t, text, "duration must be 30m or 1h")

	result, text = callTool(t, session, "elevate_token", map[string]any{"code": "000000", "duration": "30m"})
	require.True(t, result.IsError)
	require.Contains(t, text, "HTTP 403")
}

func Test_authenticationRules(t *testing.T) {
	t.Parallel()

	f := newFixture(t)

	t.Run("anonymous requests are refused", func(t *testing.T) {
		response, err := http.Post(f.url+"/api/mcp", "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}`))
		require.NoError(t, err)
		defer response.Body.Close()
		require.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, response.StatusCode)
	})

	t.Run("cookie sessions are refused, bearer tokens work", func(t *testing.T) {
		token, _, err := f.jwt.GenerateToken(&portainer.TokenData{ID: f.adminUser.ID, Username: f.adminUser.Username, Role: f.adminUser.Role})
		require.NoError(t, err)

		request, _ := http.NewRequest(http.MethodPost, f.url+"/api/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}`))
		request.Header.Set("Content-Type", "application/json")
		request.AddCookie(&http.Cookie{Name: portainer.AuthCookieKey, Value: token})
		response, err := http.DefaultClient.Do(request)
		require.NoError(t, err)
		defer response.Body.Close()
		require.Equal(t, http.StatusBadRequest, response.StatusCode)

		session := f.connect(t, map[string]string{"Authorization": "Bearer " + token})
		result, text := callTool(t, session, "list_environments", nil)
		require.False(t, result.IsError, text)
		_, text = callTool(t, session, "current_key", nil)
		require.Contains(t, text, "bearer token")
	})

	t.Run("a session cannot be reused with another user's key", func(t *testing.T) {
		headersA, _ := f.apiKeyHeaders(t, portainer.APIKeyAccessPresetManage)
		other := &portainer.User{ID: 3, Username: "other", Role: portainer.AdministratorRole}
		require.NoError(t, f.store.User().Create(other))
		rawB, keyB, err := f.apiKeys.GenerateApiKey(*other, "b")
		require.NoError(t, err)
		keyB.AccessPreset = portainer.APIKeyAccessPresetManage
		require.NoError(t, f.apiKeys.UpdateAPIKey(keyB))

		initialize := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}`
		request, _ := http.NewRequest(http.MethodPost, f.url+"/api/mcp", strings.NewReader(initialize))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json, text/event-stream")
		request.Header.Set(portainer.APIKeyHeader, headersA[portainer.APIKeyHeader])
		response, err := http.DefaultClient.Do(request)
		require.NoError(t, err)
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		require.Equal(t, http.StatusOK, response.StatusCode, string(body))
		sessionID := response.Header.Get("Mcp-Session-Id")
		require.NotEmpty(t, sessionID, string(body))

		toolsList := `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
		request, _ = http.NewRequest(http.MethodPost, f.url+"/api/mcp", strings.NewReader(toolsList))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json, text/event-stream")
		request.Header.Set("Mcp-Session-Id", sessionID)
		request.Header.Set(portainer.APIKeyHeader, rawB)
		response, err = http.DefaultClient.Do(request)
		require.NoError(t, err)
		defer response.Body.Close()
		require.Equal(t, http.StatusNotFound, response.StatusCode)
		refused, _ := io.ReadAll(response.Body)
		require.Contains(t, string(refused), "Session not found")
	})
}
