package stacks

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	portainer "github.com/portainer/portainer/api"
	"github.com/portainer/portainer/api/datastore"
	httperrors "github.com/portainer/portainer/api/http/errors"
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

	h := NewHandler(testhelpers.NewTestRequestBouncer(), nil)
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

	deployer := h.StackDeployer.(*testhelpers.TestStackDeployer)
	assert.Equal(t, 1, deployer.DeployComposeCallCount)
	assert.Equal(t, 0, deployer.DeploySwarmCallCount)

	updated, err := store.Stack().Read(stack.ID)
	require.NoError(t, err)
	assert.Equal(t, portainer.StackStatusActive, updated.Status)
}

func TestStackForceUpdate_FileBasedSwarmStack_Redeploys(t *testing.T) {
	t.Parallel()
	h, store := newStackForceUpdateHandler(t)

	stack := &portainer.Stack{
		ID:         1,
		Name:       "test-stack",
		Type:       portainer.DockerSwarmStack,
		EndpointID: 1,
		Status:     portainer.StackStatusActive,
		CreatedBy:  "admin",
	}
	require.NoError(t, store.Stack().Create(stack))

	w := httptest.NewRecorder()
	h.ServeHTTP(w, forceUpdateRequest(stack.ID))

	assert.Equal(t, http.StatusOK, w.Code)

	deployer := h.StackDeployer.(*testhelpers.TestStackDeployer)
	assert.Equal(t, 1, deployer.DeploySwarmCallCount)
	assert.Equal(t, 0, deployer.DeployComposeCallCount)
}

func TestStackForceUpdate_ErrorStack_IsStillUpdatable(t *testing.T) {
	t.Parallel()
	h, store := newStackForceUpdateHandler(t)

	stack := &portainer.Stack{
		ID:         1,
		Type:       portainer.DockerComposeStack,
		EndpointID: 1,
		Status:     portainer.StackStatusError,
		CreatedBy:  "admin",
	}
	require.NoError(t, store.Stack().Create(stack))

	w := httptest.NewRecorder()
	h.ServeHTTP(w, forceUpdateRequest(stack.ID))

	assert.Equal(t, http.StatusOK, w.Code)
}

type endpointDeniedBouncer struct {
	security.BouncerService
}

func (endpointDeniedBouncer) AuthorizedEndpointOperation(*http.Request, *portainer.Endpoint) error {
	return httperrors.ErrEndpointAccessDenied
}

func TestStackForceUpdate_NoEndpointAccess_ReturnsForbidden(t *testing.T) {
	t.Parallel()

	_, store := datastore.MustNewTestStore(t, true, false)
	require.NoError(t, store.Endpoint().Create(&portainer.Endpoint{ID: 1}))

	h := NewHandler(endpointDeniedBouncer{testhelpers.NewTestRequestBouncer()}, nil)
	h.DataStore = store
	h.StackDeployer = testhelpers.NewTestStackDeployer()

	stack := &portainer.Stack{
		ID:         1,
		Type:       portainer.DockerComposeStack,
		EndpointID: 1,
		Status:     portainer.StackStatusActive,
		CreatedBy:  "admin",
	}
	require.NoError(t, store.Stack().Create(stack))

	req := httptest.NewRequest(http.MethodPost, "/stacks/1/forceupdate", nil)
	req = req.WithContext(security.StoreTokenData(req, &portainer.TokenData{ID: 2, Username: "stranger", Role: portainer.StandardUserRole}))

	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestStackForceUpdate_DeployerError_ReturnsServerErrorAndMarksStack(t *testing.T) {
	t.Parallel()
	h, store := newStackForceUpdateHandler(t)

	deployer := h.StackDeployer.(*testhelpers.TestStackDeployer)
	deployer.DeployComposeErr = errors.New("registry unavailable")

	stack := &portainer.Stack{
		ID:         1,
		Type:       portainer.DockerComposeStack,
		EndpointID: 1,
		Status:     portainer.StackStatusActive,
		CreatedBy:  "admin",
	}
	require.NoError(t, store.Stack().Create(stack))

	w := httptest.NewRecorder()
	h.ServeHTTP(w, forceUpdateRequest(stack.ID))

	assert.Equal(t, http.StatusInternalServerError, w.Code)

	updated, err := store.Stack().Read(stack.ID)
	require.NoError(t, err)
	assert.Equal(t, portainer.StackStatusError, updated.Status)
}

func TestStackForceUpdate_RemovedEditor_FallsBackToCreator(t *testing.T) {
	t.Parallel()
	h, store := newStackForceUpdateHandler(t)

	stack := &portainer.Stack{
		ID:         1,
		Type:       portainer.DockerComposeStack,
		EndpointID: 1,
		Status:     portainer.StackStatusActive,
		CreatedBy:  "admin",
		UpdatedBy:  "removed-editor",
	}
	require.NoError(t, store.Stack().Create(stack))

	w := httptest.NewRecorder()
	h.ServeHTTP(w, forceUpdateRequest(stack.ID))

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestStackForceUpdate_PassesPruneOptionToDeployer(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		stackType  portainer.StackType
		composeCmp func(d *testhelpers.TestStackDeployer) int
	}{
		{"compose", portainer.DockerComposeStack, func(d *testhelpers.TestStackDeployer) int { return d.DeployComposeCallCount }},
		{"swarm", portainer.DockerSwarmStack, func(d *testhelpers.TestStackDeployer) int { return d.DeploySwarmCallCount }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h, store := newStackForceUpdateHandler(t)

			stack := &portainer.Stack{
				ID:         1,
				Type:       tc.stackType,
				EndpointID: 1,
				Status:     portainer.StackStatusActive,
				CreatedBy:  "admin",
				Option:     &portainer.StackOption{Prune: true},
			}
			require.NoError(t, store.Stack().Create(stack))

			w := httptest.NewRecorder()
			h.ServeHTTP(w, forceUpdateRequest(stack.ID))

			assert.Equal(t, http.StatusOK, w.Code)
			deployer := h.StackDeployer.(*testhelpers.TestStackDeployer)
			assert.Equal(t, 1, tc.composeCmp(deployer))
			assert.True(t, deployer.LastPrune)
		})
	}
}

func TestStackForceUpdate_MissingEndpoint_ReturnsNotFound(t *testing.T) {
	t.Parallel()
	h, store := newStackForceUpdateHandler(t)

	stack := &portainer.Stack{
		ID:         1,
		Type:       portainer.DockerComposeStack,
		EndpointID: 99,
		Status:     portainer.StackStatusActive,
	}
	require.NoError(t, store.Stack().Create(stack))

	w := httptest.NewRecorder()
	h.ServeHTTP(w, forceUpdateRequest(stack.ID))

	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestStackForceUpdate_StandardUser_CanForceUpdate(t *testing.T) {
	t.Parallel()
	h, store := newStackForceUpdateHandler(t)

	stack := &portainer.Stack{
		ID:         1,
		Type:       portainer.DockerComposeStack,
		EndpointID: 1,
		Status:     portainer.StackStatusActive,
		CreatedBy:  "admin",
	}
	require.NoError(t, store.Stack().Create(stack))

	req := httptest.NewRequest(http.MethodPost, "/stacks/1/forceupdate", nil)
	req = req.WithContext(security.StoreTokenData(req, &portainer.TokenData{ID: 2, Username: "operator", Role: portainer.StandardUserRole}))

	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, 1, h.StackDeployer.(*testhelpers.TestStackDeployer).DeployComposeCallCount)
}

func TestStackForceUpdate_RemovedEditorAndCreator_ReturnsConflict(t *testing.T) {
	t.Parallel()
	h, store := newStackForceUpdateHandler(t)

	stack := &portainer.Stack{
		ID:         1,
		Type:       portainer.DockerComposeStack,
		EndpointID: 1,
		Status:     portainer.StackStatusActive,
		CreatedBy:  "removed-creator",
		UpdatedBy:  "removed-editor",
	}
	require.NoError(t, store.Stack().Create(stack))

	w := httptest.NewRecorder()
	h.ServeHTTP(w, forceUpdateRequest(stack.ID))

	assert.Equal(t, http.StatusConflict, w.Code)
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
		CreatedBy:  "admin",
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
		CreatedBy:  "admin",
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
