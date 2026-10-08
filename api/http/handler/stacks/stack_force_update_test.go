package stacks

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	portainer "github.com/portainer/portainer/api"
	"github.com/portainer/portainer/api/datastore"
	"github.com/portainer/portainer/api/http/security"
	"github.com/portainer/portainer/api/internal/testhelpers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func forceUpdateRequest(stackID portainer.StackID) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/stacks/"+strconv.Itoa(int(stackID))+"/forceupdate", nil)
	return req.WithContext(security.StoreTokenData(req, &portainer.TokenData{ID: 1, Username: "admin", Role: portainer.AdministratorRole}))
}

func newStackForceUpdateHandler(t *testing.T) (*Handler, *datastore.Store) {
	t.Helper()

	_, store := datastore.MustNewTestStore(t, true, false)
	require.NoError(t, store.User().Create(&portainer.User{
		ID:       1,
		Username: "admin",
		Role:     portainer.AdministratorRole,
	}))
	require.NoError(t, store.Endpoint().Create(&portainer.Endpoint{ID: 1}))

	h := NewHandler(testhelpers.NewTestRequestBouncer())
	h.DataStore = store
	h.StackDeployer = testhelpers.NewTestStackDeployer()

	return h, store
}

func TestStackForceUpdate_FileBasedComposeStack_RedeploysWithPull(t *testing.T) {
	t.Parallel()
	h, store := newStackForceUpdateHandler(t)

	stack := &portainer.Stack{
		ID:         1,
		Name:       "test-stack",
		Type:       portainer.DockerComposeStack,
		EndpointID: 1,
		Status:     portainer.StackStatusActive,
		CreatedBy:  "admin",
	}
	require.NoError(t, store.Stack().Create(stack))

	w := httptest.NewRecorder()
	h.ServeHTTP(w, forceUpdateRequest(stack.ID))

	assert.Equal(t, http.StatusOK, w.Code)

	updated, err := store.Stack().Read(stack.ID)
	require.NoError(t, err)
	assert.Equal(t, portainer.StackStatusActive, updated.Status)
}

func TestStackForceUpdate_InvalidID_ReturnsBadRequest(t *testing.T) {
	t.Parallel()
	h, _ := newStackForceUpdateHandler(t)

	req := httptest.NewRequest(http.MethodPost, "/stacks/abc/forceupdate", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestStackForceUpdate_UnknownStack_ReturnsNotFound(t *testing.T) {
	t.Parallel()
	h, _ := newStackForceUpdateHandler(t)

	w := httptest.NewRecorder()
	h.ServeHTTP(w, forceUpdateRequest(42))

	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestStackForceUpdate_KubernetesStack_ReturnsBadRequest(t *testing.T) {
	t.Parallel()
	h, store := newStackForceUpdateHandler(t)

	stack := &portainer.Stack{
		ID:         1,
		Type:       portainer.KubernetesStack,
		EndpointID: 1,
		Status:     portainer.StackStatusActive,
	}
	require.NoError(t, store.Stack().Create(stack))

	w := httptest.NewRecorder()
	h.ServeHTTP(w, forceUpdateRequest(stack.ID))

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestStackForceUpdate_GitStack_ReturnsBadRequest(t *testing.T) {
	t.Parallel()
	h, store := newStackForceUpdateHandler(t)

	stack := &portainer.Stack{
		ID:         1,
		Type:       portainer.DockerComposeStack,
		EndpointID: 1,
		Status:     portainer.StackStatusActive,
		WorkflowID: 7,
	}
	require.NoError(t, store.Stack().Create(stack))

	w := httptest.NewRecorder()
	h.ServeHTTP(w, forceUpdateRequest(stack.ID))

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestStackForceUpdate_DeployingStack_ReturnsConflict(t *testing.T) {
	t.Parallel()
	h, store := newStackForceUpdateHandler(t)

	stack := &portainer.Stack{
		ID:         1,
		Type:       portainer.DockerComposeStack,
		EndpointID: 1,
		Status:     portainer.StackStatusDeploying,
	}
	require.NoError(t, store.Stack().Create(stack))

	w := httptest.NewRecorder()
	h.ServeHTTP(w, forceUpdateRequest(stack.ID))

	assert.Equal(t, http.StatusConflict, w.Code)
}

func TestStackForceUpdate_InactiveStack_ReturnsBadRequest(t *testing.T) {
	t.Parallel()
	h, store := newStackForceUpdateHandler(t)

	stack := &portainer.Stack{
		ID:         1,
		Type:       portainer.DockerComposeStack,
		EndpointID: 1,
		Status:     portainer.StackStatusInactive,
	}
	require.NoError(t, store.Stack().Create(stack))

	w := httptest.NewRecorder()
	h.ServeHTTP(w, forceUpdateRequest(stack.ID))

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestStackForceUpdate_MissingStackAuthor_ReturnsConflict(t *testing.T) {
	t.Parallel()
	h, store := newStackForceUpdateHandler(t)

	stack := &portainer.Stack{
		ID:         1,
		Type:       portainer.DockerComposeStack,
		EndpointID: 1,
		Status:     portainer.StackStatusActive,
		CreatedBy:  "deleted-user",
	}
	require.NoError(t, store.Stack().Create(stack))

	w := httptest.NewRecorder()
	h.ServeHTTP(w, forceUpdateRequest(stack.ID))

	assert.Equal(t, http.StatusConflict, w.Code)
}
