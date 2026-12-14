package mcpfacade

import (
	"sync"
	"time"

	portainer "github.com/portainer/portainer/api"
)

// session keeps the server-side state of one MCP streamable HTTP session: the
// environment selected with select_environment and the user that opened it.
type session struct {
	id         string
	userID     portainer.UserID
	endpointID portainer.EndpointID
	lastSeen   time.Time
}

// sessionStore is an in-memory map of sessions keyed by the Mcp-Session-Id the
// SDK issues; idle sessions are dropped after ttl.
type sessionStore struct {
	mu      sync.Mutex
	ttl     time.Duration
	now     func() time.Time
	entries map[string]*session
}

func newSessionStore(ttl time.Duration) *sessionStore {
	return &sessionStore{ttl: ttl, now: time.Now, entries: map[string]*session{}}
}

// get returns the session for id, or nil when it is unknown or expired.
func (store *sessionStore) get(id string) *session {
	store.mu.Lock()
	defer store.mu.Unlock()

	entry, ok := store.entries[id]
	if !ok {
		return nil
	}
	if store.now().Sub(entry.lastSeen) > store.ttl {
		delete(store.entries, id)
		return nil
	}
	return entry
}

// touch creates the session when needed and marks it as seen; an existing
// session keeps its selected environment.
func (store *sessionStore) touch(id string, userID portainer.UserID) *session {
	store.mu.Lock()
	defer store.mu.Unlock()

	entry, ok := store.entries[id]
	if !ok {
		entry = &session{id: id, userID: userID}
		store.entries[id] = entry
	}
	entry.lastSeen = store.now()
	return entry
}

func (store *sessionStore) delete(id string) {
	store.mu.Lock()
	defer store.mu.Unlock()

	delete(store.entries, id)
}

// selectEnvironment remembers the environment for the session.
func (store *sessionStore) selectEnvironment(id string, endpointID portainer.EndpointID) {
	store.mu.Lock()
	defer store.mu.Unlock()

	if entry, ok := store.entries[id]; ok {
		entry.endpointID = endpointID
	}
}

func (store *sessionStore) gc() {
	store.mu.Lock()
	defer store.mu.Unlock()

	for id, entry := range store.entries {
		if store.now().Sub(entry.lastSeen) > store.ttl {
			delete(store.entries, id)
		}
	}
}
