// Package mcpfacade exposes a curated set of Portainer operations as MCP tools
// (fork feature). Every tool is a thin wrapper: it calls the REST API through
// the main router with the credentials of the caller, so access presets, the
// Docker proxy safety checks and the activity log apply unchanged.
package mcpfacade

import (
	"net/http"
	"time"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
	portainer "github.com/portainer/portainer/api"
	httperrors "github.com/portainer/portainer/api/http/errors"
	"github.com/portainer/portainer/api/http/security"
	httperror "github.com/portainer/portainer/pkg/libhttp/error"
)

const (
	// sessionIdleTTL is how long an MCP session survives without requests.
	sessionIdleTTL = 2 * time.Hour
	sessionHeader  = "Mcp-Session-Id"
)

// Handler serves the MCP streamable HTTP endpoint at /api/mcp.
type Handler struct {
	router   func() http.Handler
	sessions *sessionStore
	inner    http.Handler
}

// NewHandler creates the MCP endpoint. The endpoint accepts API keys (X-API-Key)
// and bearer tokens; cookie sessions are refused because MCP clients are not
// browsers and the CSRF rules treat them as cross-site.
func NewHandler(bouncer security.BouncerService) *Handler {
	server := mcp.NewServer(
		&mcp.Implementation{Name: "portainer", Title: "Portainer", Version: portainer.APIVersion},
		&mcp.ServerOptions{Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}}},
	)

	handler := &Handler{sessions: newSessionStore(sessionIdleTTL)}
	addTools(server, handler)

	stream := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{
		SessionTimeout:             sessionIdleTTL,
		DisableLocalhostProtection: true, // Portainer regularly sits behind a reverse proxy on localhost; the bouncer authenticates every request
	})

	handler.inner = bouncer.AuthenticatedAccess(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenData, err := security.RetrieveTokenData(r)
		if err != nil {
			httperror.WriteError(w, http.StatusForbidden, "Access denied", httperrors.ErrUnauthorized)
			return
		}
		if tokenData.APIKeyID == 0 && r.Header.Get("Authorization") == "" {
			writeJSONError(w, http.StatusBadRequest, "MCP requires an API key (X-API-Key header) or a bearer token")
			return
		}

		handler.sessions.gc()
		if sessionID := r.Header.Get(sessionHeader); sessionID != "" {
			// A session belongs to the user that opened it; nobody else may reuse its id.
			if session := handler.sessions.get(sessionID); session != nil && session.userID != tokenData.ID {
				handler.sessions.delete(sessionID)
				writeJSONError(w, http.StatusNotFound, "Session not found")
				return
			}
		}

		capture := &sessionCapture{ResponseWriter: w}
		stream.ServeHTTP(capture, r)
		if sessionID := capture.Header().Get(sessionHeader); sessionID != "" {
			handler.sessions.touch(sessionID, tokenData.ID)
		}
	}))

	return handler
}

// SetRouter wires the main router used for the internal REST calls of the tools.
func (handler *Handler) SetRouter(router func() http.Handler) {
	handler.router = router
}

func (handler *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	handler.inner.ServeHTTP(w, r)
}

// sessionCapture records the session id the SDK sets on the initialize response.
type sessionCapture struct {
	http.ResponseWriter
}

func (c *sessionCapture) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func writeJSONError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"message":"` + message + `"}`))
}
