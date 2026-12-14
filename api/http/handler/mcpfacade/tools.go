package mcpfacade

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
	portainer "github.com/portainer/portainer/api"
)

const maxToolOutputBytes = 32 * 1024

// environmentArgs is embedded by every tool that works on an environment.
type environmentArgs struct {
	EndpointID int `json:"endpoint_id,omitempty" jsonschema:"Environment (Portainer endpoint) id. Omit it to use the environment selected with select_environment."`
}

// containerListArgs filters the container list.
type containerListArgs struct {
	environmentArgs
	All bool `json:"all,omitempty" jsonschema:"Include stopped containers"`
}

func addTools(server *mcp.Server, handler *Handler) {
	mcp.AddTool(server, &mcp.Tool{Name: "list_environments", Description: "List Portainer environments (Docker/Kubernetes hosts): id, name, type (1 local Docker, 2 agent, 3 Azure, 4 Kubernetes local, 5 Kubernetes agent), status (1 up, 2 down). The id is needed by select_environment or by the endpoint_id argument of other tools."}, handler.listEnvironments)

	mcp.AddTool(server, &mcp.Tool{Name: "select_environment", Description: "Select the environment the other tools of this MCP session operate on, so their endpoint_id argument can be omitted. Call it once per session (list_environments shows the ids)."}, handler.selectEnvironment)

	mcp.AddTool(server, &mcp.Tool{Name: "current_key", Description: "Inspect the access token used for this MCP session: accessPreset, effectiveAccessPreset (temporary elevation included) and when the elevation expires."}, handler.currentKey)

	mcp.AddTool(server, &mcp.Tool{Name: "elevate_token", Description: "Temporarily elevate this access token to the manage preset for 30m or 1h with a two-factor code the token owner reads from their authenticator app (or one of their recovery codes). Needed when a tool fails with an 'access preset does not allow' error. Each code works once and for about 90 seconds."}, handler.elevateToken)

	mcp.AddTool(server, &mcp.Tool{Name: "list_containers", Description: "List containers of the selected environment: id (12 chars), name, image, state, status and whether exec is allowed for Power tokens (label portainer.infopark.power.exec=true)."}, handler.listContainers)

	mcp.AddTool(server, &mcp.Tool{Name: "container_action", Description: "Start, stop, restart, pause, unpause or kill a container given by name or id."}, handler.containerAction)

	mcp.AddTool(server, &mcp.Tool{Name: "get_container_logs", Description: "Return the last `tail` lines of a container's logs as plain text (stdout and stderr with timestamps). Optional server-side `grep` (Go regular expression, use ignore_case for case-insensitive matching) filters lines."}, handler.getContainerLogs)

	mcp.AddTool(server, &mcp.Tool{Name: "exec_in_container", Description: "Run a shell command inside a running container and return stdout, stderr and the exit code. `command` is one line, e.g. \"uname -a\". Power tokens can only exec into containers marked power_exec_allowed=true."}, handler.execInContainer)

	mcp.AddTool(server, &mcp.Tool{Name: "list_stacks", Description: "List stacks: id, name, type (2 compose, 1 swarm), status (1 running, 2 inactive, 3 deploying, 4 error) and endpoint_id."}, handler.listStacks)

	mcp.AddTool(server, &mcp.Tool{Name: "get_stack_file", Description: "Return the Compose/Swarm file of a stack."}, handler.getStackFile)

	mcp.AddTool(server, &mcp.Tool{Name: "deploy_compose_stack", Description: "Deploy a new standalone Compose stack from inline YAML content on the selected environment and return its id."}, handler.deployComposeStack)

	mcp.AddTool(server, &mcp.Tool{Name: "stack_status", Description: "Inspect a stack: name and status_text (running, inactive, deploying, error). Right after a deploy the status can still be deploying; call again until it is running."}, handler.stackStatus)

	mcp.AddTool(server, &mcp.Tool{Name: "stack_action", Description: "Start, stop or force-update a stack. forceupdate re-pulls the images and redeploys the stored file of a file-based stack."}, handler.stackAction)

	mcp.AddTool(server, &mcp.Tool{Name: "delete_stack", Description: "Delete a stack together with its containers."}, handler.deleteStack)

	mcp.AddTool(server, &mcp.Tool{Name: "list_services", Description: "List Swarm services of the selected environment: id (12 chars), name, image and replicas."}, handler.listServices)

	mcp.AddTool(server, &mcp.Tool{Name: "update_service_image", Description: "Change the image of a Swarm service (rolling update); handles the Docker API version contract internally."}, handler.updateServiceImage)
}

type noArgs struct{}

func (handler *Handler) listEnvironments(ctx context.Context, req *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
	client := handler.client(req)
	response := client.do(ctx, http.MethodGet, "/api/endpoints", url.Values{"excludeSnapshots": {"true"}}, nil)
	if err := response.err(); err != nil {
		return errorResult(err), nil, nil
	}

	var endpoints []struct {
		ID     int    `json:"Id"`
		Name   string `json:"Name"`
		Type   int    `json:"Type"`
		Status int    `json:"Status"`
	}
	if err := json.Unmarshal(response.body, &endpoints); err != nil {
		return errorResult(err), nil, nil
	}

	result := make([]map[string]any, 0, len(endpoints))
	for _, e := range endpoints {
		result = append(result, map[string]any{"id": e.ID, "name": e.Name, "type": e.Type, "status": e.Status})
	}
	return jsonResult(result)
}

type selectEnvironmentArgs struct {
	EnvironmentID int `json:"environment_id" jsonschema:"Environment id from list_environments"`
}

func (handler *Handler) selectEnvironment(ctx context.Context, req *mcp.CallToolRequest, in selectEnvironmentArgs) (*mcp.CallToolResult, any, error) {
	client := handler.client(req)
	response := client.do(ctx, http.MethodGet, fmt.Sprintf("/api/endpoints/%d", in.EnvironmentID), url.Values{"excludeSnapshot": {"true"}}, nil)
	if err := response.err(); err != nil {
		return errorResult(fmt.Errorf("environment %d: %w", in.EnvironmentID, err)), nil, nil
	}

	var endpoint struct {
		ID   int    `json:"Id"`
		Name string `json:"Name"`
		Type int    `json:"Type"`
	}
	_ = json.Unmarshal(response.body, &endpoint)

	if sessionID := client.sessionID(); sessionID != "" {
		handler.sessions.selectEnvironment(sessionID, portainer.EndpointID(in.EnvironmentID))
	}

	return textResult(fmt.Sprintf("Selected environment %d (%s). The other tools now use it unless endpoint_id is passed.", endpoint.ID, endpoint.Name))
}

func (handler *Handler) currentKey(ctx context.Context, req *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
	client := handler.client(req)
	if client.header.Get(portainer.APIKeyHeader) == "" {
		return errorResult(fmt.Errorf("no access token: the session was opened with a bearer token")), nil, nil
	}
	return client.passThrough(ctx, http.MethodGet, "/api/users/me/current-api-key", nil, nil)
}

type elevateTokenArgs struct {
	Code     string `json:"code" jsonschema:"6-digit two-factor code or a recovery code from the token owner"`
	Duration string `json:"duration" jsonschema:"Elevation length: 30m or 1h"`
}

func (handler *Handler) elevateToken(ctx context.Context, req *mcp.CallToolRequest, in elevateTokenArgs) (*mcp.CallToolResult, any, error) {
	if in.Duration != "30m" && in.Duration != "1h" {
		return errorResult(fmt.Errorf("duration must be 30m or 1h")), nil, nil
	}
	client := handler.client(req)
	key := client.do(ctx, http.MethodGet, "/api/users/me/current-api-key", nil, nil)
	if err := key.err(); err != nil {
		return errorResult(err), nil, nil
	}
	var current struct {
		ID int `json:"id"`
	}
	if err := json.Unmarshal(key.body, &current); err != nil {
		return errorResult(err), nil, nil
	}

	body, _ := json.Marshal(map[string]string{"code": in.Code, "duration": in.Duration})
	return client.passThrough(ctx, http.MethodPost, fmt.Sprintf("/api/users/me/tokens/%d/elevation", current.ID), nil, body)
}

func (handler *Handler) listContainers(ctx context.Context, req *mcp.CallToolRequest, in containerListArgs) (*mcp.CallToolResult, any, error) {
	client := handler.client(req)
	endpointID, err := client.endpoint(in.environmentArgs)
	if err != nil {
		return errorResult(err), nil, nil
	}

	query := url.Values{"all": {fmt.Sprint(in.All)}}
	response := client.do(ctx, http.MethodGet, dockerPath(endpointID, "/containers/json"), query, nil)
	if err := response.err(); err != nil {
		return errorResult(err), nil, nil
	}

	var containers []struct {
		ID      string            `json:"Id"`
		Names   []string          `json:"Names"`
		Image   string            `json:"Image"`
		State   string            `json:"State"`
		Status  string            `json:"Status"`
		Labels  map[string]string `json:"Labels"`
		Command string            `json:"Command"`
	}
	if err := json.Unmarshal(response.body, &containers); err != nil {
		return errorResult(err), nil, nil
	}

	result := make([]map[string]any, 0, len(containers))
	for _, c := range containers {
		name := c.ID
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		result = append(result, map[string]any{
			"id":                 c.ID[:12],
			"name":               name,
			"image":              c.Image,
			"state":              c.State,
			"status":             c.Status,
			"power_exec_allowed": c.Labels["portainer.infopark.power.exec"] == "true",
		})
	}
	return jsonResult(result)
}

type containerActionArgs struct {
	environmentArgs
	Container string `json:"container" jsonschema:"Container name or id"`
	Action    string `json:"action" jsonschema:"Action: start, stop, restart, pause, unpause or kill"`
}

func (handler *Handler) containerAction(ctx context.Context, req *mcp.CallToolRequest, in containerActionArgs) (*mcp.CallToolResult, any, error) {
	if !slices.Contains([]string{"start", "stop", "restart", "pause", "unpause", "kill"}, in.Action) {
		return errorResult(fmt.Errorf("action must be start, stop, restart, pause, unpause or kill")), nil, nil
	}
	client := handler.client(req)
	endpointID, err := client.endpoint(in.environmentArgs)
	if err != nil {
		return errorResult(err), nil, nil
	}

	response := client.do(ctx, http.MethodPost, dockerPath(endpointID, "/containers/"+url.PathEscape(in.Container)+"/"+in.Action), nil, nil)
	if err := response.err(); err != nil {
		return errorResult(err), nil, nil
	}
	return textResult(fmt.Sprintf("%s %s: done", in.Action, in.Container))
}

type containerLogsArgs struct {
	environmentArgs
	Container  string `json:"container" jsonschema:"Container name or id"`
	Tail       int    `json:"tail" jsonschema:"Number of lines from the end of the log (default 100)"`
	Grep       string `json:"grep,omitempty" jsonschema:"Go regular expression; only matching lines are returned"`
	IgnoreCase bool   `json:"ignore_case,omitempty" jsonschema:"Case-insensitive grep"`
}

func (handler *Handler) getContainerLogs(ctx context.Context, req *mcp.CallToolRequest, in containerLogsArgs) (*mcp.CallToolResult, any, error) {
	client := handler.client(req)
	endpointID, containerID, _, err := client.resolveContainer(ctx, in.environmentArgs, in.Container)
	if err != nil {
		return errorResult(err), nil, nil
	}

	if in.Tail <= 0 {
		in.Tail = 100
	}
	query := url.Values{"tail": {fmt.Sprint(in.Tail)}, "stdout": {"true"}, "stderr": {"true"}}
	if in.Grep != "" {
		query.Set("grep", in.Grep)
	}
	if in.IgnoreCase {
		query.Set("ignoreCase", "true")
	}
	response := client.do(ctx, http.MethodGet, fmt.Sprintf("/api/endpoints/%d/containers/%s/logs/text", endpointID, containerID), query, nil)
	if err := response.err(); err != nil {
		return errorResult(err), nil, nil
	}
	return textResult(truncate(string(response.body), maxToolOutputBytes))
}

type execArgs struct {
	environmentArgs
	Container string `json:"container" jsonschema:"Container name or id"`
	Command   string `json:"command" jsonschema:"One shell line, e.g. uname -a"`
}

func (handler *Handler) execInContainer(ctx context.Context, req *mcp.CallToolRequest, in execArgs) (*mcp.CallToolResult, any, error) {
	client := handler.client(req)
	endpointID, containerID, tty, err := client.resolveContainer(ctx, in.environmentArgs, in.Container)
	if err != nil {
		return errorResult(err), nil, nil
	}

	create, _ := json.Marshal(map[string]any{"AttachStdout": true, "AttachStderr": true, "Cmd": []string{"sh", "-c", in.Command}})
	created := client.do(ctx, http.MethodPost, dockerPath(endpointID, "/containers/"+containerID+"/exec"), nil, create)
	if err := created.err(); err != nil {
		return errorResult(err), nil, nil
	}
	var exec struct {
		ID string `json:"Id"`
	}
	if err := json.Unmarshal(created.body, &exec); err != nil {
		return errorResult(err), nil, nil
	}

	start, _ := json.Marshal(map[string]any{"Detach": false, "Tty": false})
	started := client.do(ctx, http.MethodPost, dockerPath(endpointID, "/exec/"+exec.ID+"/start"), nil, start)
	if err := started.err(); err != nil {
		return errorResult(err), nil, nil
	}

	stdout, stderr := demuxDockerStream(started.body, tty)
	exitCode := -1
	inspected := client.do(ctx, http.MethodGet, dockerPath(endpointID, "/exec/"+exec.ID+"/json"), nil, nil)
	if inspected.err() == nil {
		var info struct {
			ExitCode int `json:"ExitCode"`
		}
		if json.Unmarshal(inspected.body, &info) == nil {
			exitCode = info.ExitCode
		}
	}

	return jsonResult(map[string]any{
		"stdout":    truncate(stdout, maxToolOutputBytes/2),
		"stderr":    truncate(stderr, maxToolOutputBytes/2),
		"exit_code": exitCode,
	})
}

func (handler *Handler) listStacks(ctx context.Context, req *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
	client := handler.client(req)
	response := client.do(ctx, http.MethodGet, "/api/stacks", nil, nil)
	if err := response.err(); err != nil {
		return errorResult(err), nil, nil
	}

	var stacks []struct {
		ID         int    `json:"Id"`
		Name       string `json:"Name"`
		Type       int    `json:"Type"`
		Status     int    `json:"Status"`
		EndpointID int    `json:"EndpointId"`
	}
	if err := json.Unmarshal(response.body, &stacks); err != nil {
		return errorResult(err), nil, nil
	}

	result := make([]map[string]any, 0, len(stacks))
	for _, s := range stacks {
		result = append(result, map[string]any{"id": s.ID, "name": s.Name, "type": s.Type, "status": s.Status, "status_text": stackStatusText(s.Status), "endpoint_id": s.EndpointID})
	}
	return jsonResult(result)
}

type stackArgs struct {
	environmentArgs
	StackID int `json:"stack_id" jsonschema:"Stack id from list_stacks"`
}

func (handler *Handler) getStackFile(ctx context.Context, req *mcp.CallToolRequest, in stackArgs) (*mcp.CallToolResult, any, error) {
	client := handler.client(req)
	endpointID, err := client.stackEndpoint(ctx, in.environmentArgs, in.StackID)
	if err != nil {
		return errorResult(err), nil, nil
	}
	response := client.do(ctx, http.MethodGet, fmt.Sprintf("/api/stacks/%d/file", in.StackID), url.Values{"endpointId": {fmt.Sprint(endpointID)}}, nil)
	if err := response.err(); err != nil {
		return errorResult(err), nil, nil
	}
	var file struct {
		StackFileContent string `json:"StackFileContent"`
	}
	if err := json.Unmarshal(response.body, &file); err != nil {
		return errorResult(err), nil, nil
	}
	return textResult(file.StackFileContent)
}

type deployStackArgs struct {
	environmentArgs
	Name        string `json:"name" jsonschema:"Stack name (unique, lowercase)"`
	ComposeFile string `json:"compose_file" jsonschema:"Inline docker-compose.yml content"`
}

func (handler *Handler) deployComposeStack(ctx context.Context, req *mcp.CallToolRequest, in deployStackArgs) (*mcp.CallToolResult, any, error) {
	client := handler.client(req)
	endpointID, err := client.endpoint(in.environmentArgs)
	if err != nil {
		return errorResult(err), nil, nil
	}

	body, _ := json.Marshal(map[string]any{"Name": in.Name, "StackFileContent": in.ComposeFile, "Env": []any{}})
	response := client.do(ctx, http.MethodPost, "/api/stacks/create/standalone/string", url.Values{"endpointId": {fmt.Sprint(endpointID)}}, body)
	if err := response.err(); err != nil {
		return errorResult(err), nil, nil
	}
	var stack struct {
		ID     int    `json:"Id"`
		Name   string `json:"Name"`
		Status int    `json:"Status"`
	}
	if err := json.Unmarshal(response.body, &stack); err != nil {
		return errorResult(err), nil, nil
	}
	return jsonResult(map[string]any{"id": stack.ID, "name": stack.Name, "status": stack.Status, "status_text": stackStatusText(stack.Status)})
}

func (handler *Handler) stackStatus(ctx context.Context, req *mcp.CallToolRequest, in stackArgs) (*mcp.CallToolResult, any, error) {
	client := handler.client(req)
	endpointID, err := client.stackEndpoint(ctx, in.environmentArgs, in.StackID)
	if err != nil {
		return errorResult(err), nil, nil
	}
	response := client.do(ctx, http.MethodGet, fmt.Sprintf("/api/stacks/%d", in.StackID), url.Values{"endpointId": {fmt.Sprint(endpointID)}}, nil)
	if err := response.err(); err != nil {
		return errorResult(err), nil, nil
	}
	var stack struct {
		ID     int    `json:"Id"`
		Name   string `json:"Name"`
		Status int    `json:"Status"`
	}
	if err := json.Unmarshal(response.body, &stack); err != nil {
		return errorResult(err), nil, nil
	}
	return jsonResult(map[string]any{"id": stack.ID, "name": stack.Name, "status": stack.Status, "status_text": stackStatusText(stack.Status)})
}

type stackActionArgs struct {
	stackArgs
	Action string `json:"action" jsonschema:"Action: start, stop or forceupdate"`
}

func (handler *Handler) stackAction(ctx context.Context, req *mcp.CallToolRequest, in stackActionArgs) (*mcp.CallToolResult, any, error) {
	if !slices.Contains([]string{"start", "stop", "forceupdate"}, in.Action) {
		return errorResult(fmt.Errorf("action must be start, stop or forceupdate")), nil, nil
	}
	client := handler.client(req)
	endpointID, err := client.stackEndpoint(ctx, in.environmentArgs, in.StackID)
	if err != nil {
		return errorResult(err), nil, nil
	}
	response := client.do(ctx, http.MethodPost, fmt.Sprintf("/api/stacks/%d/%s", in.StackID, in.Action), url.Values{"endpointId": {fmt.Sprint(endpointID)}}, nil)
	if err := response.err(); err != nil {
		return errorResult(err), nil, nil
	}
	return textResult(fmt.Sprintf("%s stack %d: done", in.Action, in.StackID))
}

func (handler *Handler) deleteStack(ctx context.Context, req *mcp.CallToolRequest, in stackArgs) (*mcp.CallToolResult, any, error) {
	client := handler.client(req)
	endpointID, err := client.stackEndpoint(ctx, in.environmentArgs, in.StackID)
	if err != nil {
		return errorResult(err), nil, nil
	}
	response := client.do(ctx, http.MethodDelete, fmt.Sprintf("/api/stacks/%d", in.StackID), url.Values{"endpointId": {fmt.Sprint(endpointID)}, "external": {"false"}}, nil)
	if err := response.err(); err != nil {
		return errorResult(err), nil, nil
	}
	return textResult(fmt.Sprintf("deleted stack %d", in.StackID))
}

func (handler *Handler) listServices(ctx context.Context, req *mcp.CallToolRequest, in environmentArgs) (*mcp.CallToolResult, any, error) {
	client := handler.client(req)
	endpointID, err := client.endpoint(in)
	if err != nil {
		return errorResult(err), nil, nil
	}
	response := client.do(ctx, http.MethodGet, dockerPath(endpointID, "/services"), nil, nil)
	if err := response.err(); err != nil {
		return errorResult(err), nil, nil
	}

	var services []struct {
		ID   string `json:"ID"`
		Spec struct {
			Name string `json:"Name"`
			Mode struct {
				Replicated struct {
					Replicas int `json:"Replicas"`
				} `json:"Replicated"`
			} `json:"Mode"`
			TaskTemplate struct {
				ContainerSpec struct {
					Image string `json:"Image"`
				} `json:"ContainerSpec"`
			} `json:"TaskTemplate"`
		} `json:"Spec"`
	}
	if err := json.Unmarshal(response.body, &services); err != nil {
		return errorResult(err), nil, nil
	}

	result := make([]map[string]any, 0, len(services))
	for _, s := range services {
		result = append(result, map[string]any{"id": s.ID[:12], "name": s.Spec.Name, "image": s.Spec.TaskTemplate.ContainerSpec.Image, "replicas": s.Spec.Mode.Replicated.Replicas})
	}
	return jsonResult(result)
}

type serviceImageArgs struct {
	environmentArgs
	Service string `json:"service" jsonschema:"Service name or id"`
	Image   string `json:"image" jsonschema:"New image reference"`
}

func (handler *Handler) updateServiceImage(ctx context.Context, req *mcp.CallToolRequest, in serviceImageArgs) (*mcp.CallToolResult, any, error) {
	client := handler.client(req)
	endpointID, err := client.endpoint(in.environmentArgs)
	if err != nil {
		return errorResult(err), nil, nil
	}

	current := client.do(ctx, http.MethodGet, dockerPath(endpointID, "/services/"+url.PathEscape(in.Service)), nil, nil)
	if err := current.err(); err != nil {
		return errorResult(err), nil, nil
	}
	var service struct {
		Version struct {
			Index int `json:"Index"`
		} `json:"Version"`
		Spec json.RawMessage `json:"Spec"`
	}
	if err := json.Unmarshal(current.body, &service); err != nil {
		return errorResult(err), nil, nil
	}

	var spec map[string]any
	if err := json.Unmarshal(service.Spec, &spec); err != nil {
		return errorResult(err), nil, nil
	}
	taskTemplate, _ := spec["TaskTemplate"].(map[string]any)
	containerSpec, _ := taskTemplate["ContainerSpec"].(map[string]any)
	containerSpec["Image"] = in.Image
	taskTemplate["ContainerSpec"] = containerSpec
	spec["TaskTemplate"] = taskTemplate
	body, _ := json.Marshal(spec)

	updated := client.do(ctx, http.MethodPost, dockerPath(endpointID, "/services/"+url.PathEscape(in.Service)+"/update"), url.Values{"version": {fmt.Sprint(service.Version.Index)}}, body)
	if err := updated.err(); err != nil {
		return errorResult(err), nil, nil
	}
	return jsonResult(map[string]any{"service": in.Service, "image": in.Image, "reply": json.RawMessage(updated.body)})
}

// toolClient issues REST requests on behalf of the caller through the main router.
type toolClient struct {
	handler *Handler
	header  http.Header
	sid     string
}

type restResponse struct {
	status int
	body   []byte
}

// err turns an HTTP failure into an error carrying the API message (preset hints included).
func (response restResponse) err() error {
	if response.status < 400 {
		return nil
	}

	var payload struct {
		Message string `json:"message"`
		Details string `json:"details"`
	}
	_ = json.Unmarshal(response.body, &payload)
	text := payload.Message
	if payload.Details != "" {
		text += ": " + payload.Details
	}
	if text == "" {
		text = truncate(strings.TrimSpace(string(response.body)), 200)
	}
	return fmt.Errorf("HTTP %d: %s", response.status, text)
}

func (handler *Handler) client(req *mcp.CallToolRequest) *toolClient {
	client := &toolClient{handler: handler, header: http.Header{}}
	if req.Extra != nil {
		for _, name := range []string{portainer.APIKeyHeader, "Authorization", "X-API-Key"} {
			if value := req.Extra.Header.Get(name); value != "" {
				client.header.Set(name, value)
			}
		}
	}
	if req.Session != nil {
		client.sid = req.Session.ID()
	}
	return client
}

func (client *toolClient) sessionID() string { return client.sid }

func (client *toolClient) do(ctx context.Context, method string, path string, query url.Values, body []byte) restResponse {
	target := &url.URL{Scheme: "http", Host: "portainer.internal", Path: path}
	if len(query) > 0 {
		target.RawQuery = query.Encode()
	}

	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
		client.header.Set("Content-Type", "application/json")
	}

	request, err := http.NewRequestWithContext(ctx, method, target.String(), reader)
	if err != nil {
		return restResponse{status: http.StatusInternalServerError, body: []byte(err.Error())}
	}
	request.Header = client.header.Clone()

	recorder := &responseRecorder{header: http.Header{}}
	client.handler.router().ServeHTTP(recorder, request)
	return restResponse{status: recorder.status, body: recorder.body.Bytes()}
}

// passThrough returns the raw JSON body of a REST call as the tool result.
func (client *toolClient) passThrough(ctx context.Context, method string, path string, query url.Values, body []byte) (*mcp.CallToolResult, any, error) {
	response := client.do(ctx, method, path, query, body)
	if err := response.err(); err != nil {
		return errorResult(err), nil, nil
	}
	var decoded any
	if err := json.Unmarshal(response.body, &decoded); err != nil {
		return textResult(string(response.body))
	}
	return jsonResult(decoded)
}

// endpoint resolves the environment for a call: the explicit argument wins, then the session selection.
func (client *toolClient) endpoint(in environmentArgs) (portainer.EndpointID, error) {
	if in.EndpointID != 0 {
		return portainer.EndpointID(in.EndpointID), nil
	}
	if session := client.handler.sessions.get(client.sid); session != nil && session.endpointID != 0 {
		return session.endpointID, nil
	}
	return 0, fmt.Errorf("no environment selected: call select_environment(environment_id) first or pass endpoint_id")
}

// stackEndpoint resolves the environment of a stack: explicit argument, session selection, or the stack's own environment.
func (client *toolClient) stackEndpoint(ctx context.Context, in environmentArgs, stackID int) (portainer.EndpointID, error) {
	if in.EndpointID != 0 {
		return portainer.EndpointID(in.EndpointID), nil
	}
	if session := client.handler.sessions.get(client.sid); session != nil && session.endpointID != 0 {
		return session.endpointID, nil
	}
	response := client.do(ctx, http.MethodGet, fmt.Sprintf("/api/stacks/%d", stackID), nil, nil)
	if err := response.err(); err != nil {
		return 0, err
	}
	var stack struct {
		EndpointID int `json:"EndpointId"`
	}
	if err := json.Unmarshal(response.body, &stack); err != nil {
		return 0, err
	}
	return portainer.EndpointID(stack.EndpointID), nil
}

// resolveContainer returns the full container id (and whether it has a tty) for a name or id.
func (client *toolClient) resolveContainer(ctx context.Context, in environmentArgs, container string) (endpointID portainer.EndpointID, containerID string, tty bool, err error) {
	endpointID, err = client.endpoint(in)
	if err != nil {
		return 0, "", false, err
	}
	response := client.do(ctx, http.MethodGet, dockerPath(endpointID, "/containers/"+url.PathEscape(container)+"/json"), nil, nil)
	if err = response.err(); err != nil {
		return 0, "", false, err
	}
	var info struct {
		ID     string `json:"Id"`
		Config struct {
			Tty bool `json:"Tty"`
		} `json:"Config"`
	}
	if err = json.Unmarshal(response.body, &info); err != nil {
		return 0, "", false, err
	}
	return endpointID, info.ID, info.Config.Tty, nil
}

func dockerPath(endpointID portainer.EndpointID, suffix string) string {
	return fmt.Sprintf("/api/endpoints/%d/docker%s", endpointID, suffix)
}

func stackStatusText(status int) string {
	switch status {
	case 1:
		return "running"
	case 2:
		return "inactive"
	case 3:
		return "deploying"
	case 4:
		return "error"
	default:
		return "unknown"
	}
}

// demuxDockerStream splits a Docker multiplexed stream; TTY streams are passed through as stdout.
func demuxDockerStream(stream []byte, tty bool) (string, string) {
	if tty {
		return string(stream), ""
	}

	var stdout, stderr bytes.Buffer
	for i := 0; i+8 <= len(stream); {
		kind, size := stream[i], int(stream[i+4])<<24|int(stream[i+5])<<16|int(stream[i+6])<<8|int(stream[i+7])
		end := i + 8 + size
		if end > len(stream) {
			end = len(stream)
		}
		if kind == 2 {
			stderr.Write(stream[i+8 : end])
		} else {
			stdout.Write(stream[i+8 : end])
		}
		i = end
	}
	return stdout.String(), stderr.String()
}

func truncate(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit] + fmt.Sprintf("\n... (%d bytes truncated)", len(text)-limit)
}

func textResult(text string) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
}

func jsonResult(value any) (*mcp.CallToolResult, any, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return errorResult(err), nil, nil
	}
	return textResult(string(encoded))
}

func errorResult(err error) *mcp.CallToolResult {
	result := &mcp.CallToolResult{}
	result.SetError(err)
	return result
}

// responseRecorder captures the response of an internal REST call.
type responseRecorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (r *responseRecorder) Header() http.Header { return r.header }
func (r *responseRecorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}
func (r *responseRecorder) Flush() {}

func (r *responseRecorder) Write(p []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.body.Write(p)
}
