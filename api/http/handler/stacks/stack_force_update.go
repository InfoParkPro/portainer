package stacks

import (
	"context"
	"errors"
	"net/http"
	"time"

	portainer "github.com/portainer/portainer/api"
	"github.com/portainer/portainer/api/stacks/deployments"
	httperror "github.com/portainer/portainer/pkg/libhttp/error"
	"github.com/portainer/portainer/pkg/libhttp/request"
	"github.com/portainer/portainer/pkg/libhttp/response"
)

// forceUpdateDeployTimeout bounds the synchronous redeploy, including image
// pulls from external registries. Matches the stack update handler.
const forceUpdateDeployTimeout = 15 * time.Minute

// @id StackForceUpdate
// @summary Re-pull images and redeploy a file-based stack
// @description Redeploys the stored stack definition with image pull. The
// @description definition cannot be changed through this endpoint, so a Power
// @description API token can refresh containers without editing the stack.
// @description **Access policy**: authenticated
// @tags stacks
// @security ApiKeyAuth
// @security jwt
// @param id path int true "Stack identifier"
// @success 200 {object} portainer.Stack "Success"
// @failure 400 "Invalid request"
// @failure 403 "Permission denied"
// @failure 404 "Stack not found"
// @failure 409 "Stack deployment is already in progress"
// @failure 500 "Server error"
// @router /stacks/{id}/forceupdate [post]
func (handler *Handler) stackForceUpdate(w http.ResponseWriter, r *http.Request) *httperror.HandlerError {
	stackID, err := request.RetrieveNumericRouteVariableValue(r, "id")
	if err != nil {
		return httperror.BadRequest("Invalid stack identifier route variable", err)
	}

	stack, err := handler.DataStore.Stack().Read(portainer.StackID(stackID))
	if handler.DataStore.IsErrObjectNotFound(err) {
		return httperror.NotFound("Unable to find a stack with the specified identifier inside the database", err)
	} else if err != nil {
		return httperror.InternalServerError("Unable to find a stack with the specified identifier inside the database", err)
	}

	endpoint, err := handler.DataStore.Endpoint().Endpoint(stack.EndpointID)
	if handler.DataStore.IsErrObjectNotFound(err) {
		return httperror.NotFound("Unable to find an environment with the specified identifier inside the database", err)
	} else if err != nil {
		return httperror.InternalServerError("Unable to find an environment with the specified identifier inside the database", err)
	}

	// Authorize before any stack property check so callers without endpoint
	// access cannot probe foreign stack types or statuses.
	if err := handler.requestBouncer.AuthorizedEndpointOperation(r, endpoint); err != nil {
		return httperror.Forbidden("Permission denied to access endpoint", err)
	}

	if stack.Type != portainer.DockerComposeStack && stack.Type != portainer.DockerSwarmStack {
		return httperror.BadRequest("Force update is only supported for Docker Compose and Swarm stacks", errors.New("unsupported stack type"))
	}

	if stack.WorkflowID != 0 {
		return httperror.BadRequest("Force update is only supported for file-based stacks", errors.New("git-based stacks must be redeployed through their git workflow"))
	}

	switch stack.Status {
	case portainer.StackStatusDeploying:
		return httperror.Conflict("Unable to update stack", errors.New("Stack deployment is already in progress"))
	case portainer.StackStatusInactive:
		return httperror.BadRequest("Unable to update stack", errors.New("Force update of an inactive stack is not allowed; start the stack first"))
	}

	ctx, cancel := context.WithTimeout(context.Background(), forceUpdateDeployTimeout)
	defer cancel()

	if err := deployments.ForceRedeployFileStack(ctx, stack, endpoint, handler.StackDeployer, handler.DataStore); err != nil {
		var authorMissing *deployments.StackAuthorMissingErr
		if errors.As(err, &authorMissing) {
			return httperror.Conflict("Force update for the stack isn't available", err)
		}

		if errors.Is(err, deployments.ErrStackDeploymentInProgress) {
			return httperror.Conflict("Unable to update stack", err)
		}

		if errors.Is(err, deployments.ErrStackInactive) {
			return httperror.BadRequest("Unable to update stack", err)
		}

		return httperror.InternalServerError("Failed to force update the stack", err)
	}

	updated, err := handler.DataStore.Stack().Read(portainer.StackID(stackID))
	if handler.DataStore.IsErrObjectNotFound(err) {
		return httperror.NotFound("Unable to find a stack with the specified identifier inside the database", err)
	} else if err != nil {
		return httperror.InternalServerError("Unable to find a stack with the specified identifier inside the database", err)
	}

	return response.JSON(w, updated)
}
