package forkdocs

import portainer "github.com/portainer/portainer/api"

type CapabilityDocument struct {
	Fork          string                  `json:"fork"`
	Version       string                  `json:"version"`
	Description   string                  `json:"description"`
	Discovery     []string                `json:"discovery"`
	AccessPresets map[string]AccessPreset `json:"accessPresets"`
	Methods       []MethodCapability      `json:"methods"`
	MCP           MCPCapability           `json:"mcp"`
	DockerProxy   []DockerProxyCapability `json:"dockerProxy"`
	Notes         []string                `json:"notes"`
}

// MCPCapability describes the MCP endpoint and its tools (fork feature).
type MCPCapability struct {
	URL         string   `json:"url"`
	Transport   string   `json:"transport"`
	Auth        string   `json:"auth"`
	Session     string   `json:"session"`
	Description string   `json:"description"`
	Tools       []string `json:"tools"`
}

type AccessPreset struct {
	Description string   `json:"description"`
	Allowed     []string `json:"allowed"`
	Denied      []string `json:"denied,omitempty"`
}

type MethodCapability struct {
	Method      string            `json:"method"`
	Path        string            `json:"path"`
	Access      string            `json:"access"`
	Description string            `json:"description"`
	Body        map[string]string `json:"body,omitempty"`
	Example     string            `json:"example,omitempty"`
}

type DockerProxyCapability struct {
	Method      string `json:"method"`
	Path        string `json:"path"`
	Access      string `json:"access"`
	Description string `json:"description"`
}

func Capabilities() CapabilityDocument {
	return CapabilityDocument{
		Fork:        "infopark-portainer",
		Version:     portainer.APIVersion,
		Description: "Offline machine-readable capabilities for the InfoPark Portainer CE fork.",
		Discovery: []string{
			"GET /llms.txt",
			"GET /api/system/fork-capabilities",
			"POST /api/mcp (MCP streamable HTTP; tools/list returns the tools)",
			"GET /api/docs/openapi.yaml",
			"GET /api/users/me/current-api-key",
			"GET /api/system/version",
			"GET /api/status",
		},
		AccessPresets: map[string]AccessPreset{
			"disabled": {
				Description: "API token access is disabled.",
				Allowed:     []string{},
			},
			"read_only": {
				Description: "Read-only API token access.",
				Allowed: []string{
					"GET non-websocket API routes",
					"HEAD non-websocket API routes",
					"OPTIONS non-websocket API routes",
					"POST /api/users/me/tokens/{keyID}/elevation with a two-factor or recovery code (self-service elevation to manage for 30m or 1h)",
				},
				Denied: []string{
					"GET /api/websocket/*",
					"POST, PUT, PATCH, DELETE API routes except self-service elevation",
				},
			},
			"power": {
				Description: "Read-only plus safe operational actions.",
				Allowed: []string{
					"GET non-websocket API routes",
					"HEAD non-websocket API routes",
					"OPTIONS non-websocket API routes",
					"POST /api/stacks/{id}/start",
					"POST /api/stacks/{id}/stop",
					"POST /api/stacks/{id}/forceupdate for file-based stacks: re-pull images and redeploy the stored definition; the definition cannot be changed",
					"POST /api/endpoints/{id}/docker/{version}/containers/{containerID}/start",
					"POST /api/endpoints/{id}/docker/{version}/containers/{containerID}/stop",
					"POST /api/endpoints/{id}/docker/{version}/containers/{containerID}/restart",
					"POST /api/endpoints/{id}/docker/{version}/containers/{containerID}/kill",
					"POST /api/endpoints/{id}/docker/{version}/containers/{containerID}/pause",
					"POST /api/endpoints/{id}/docker/{version}/containers/{containerID}/unpause",
					"POST /api/endpoints/{id}/docker/{version}/containers/{containerID}/exec when the container has label portainer.infopark.power.exec=true and passes safety checks",
					"POST /api/endpoints/{id}/docker/{version}/exec/{execID}/start when the exec target container passes Power exec safety checks",
					"POST /api/endpoints/{id}/docker/{version}/exec/{execID}/resize when the exec target container passes Power exec safety checks",
					"GET /api/websocket/exec for exec sessions created through an allowed container exec request",
					"PUT /api/endpoints/{id}/forceupdateservice",
					"POST /api/users/me/tokens/{keyID}/elevation with a two-factor or recovery code (self-service elevation to manage for 30m or 1h)",
				},
				Denied: []string{
					"GET /api/websocket/* except /api/websocket/exec",
					"Docker exec for containers without label portainer.infopark.power.exec=true",
					"Docker exec for privileged containers, containers with docker.sock or dangerous host mounts, or containers with SYS_ADMIN capability",
					"DELETE containers, stacks, services, volumes, networks, images, secrets, configs",
					"POST /api/endpoints/{id}/docker/{version}/services/{serviceID}/update",
					"POST /api/stacks",
					"PUT /api/stacks/{id}",
				},
			},
			"manage": {
				Description: "Full API token access equivalent to the token owner permissions.",
				Allowed:     []string{"All API routes allowed by the token owner permissions."},
				Denied: []string{
					"While a token is only manage through a temporary elevation (temporaryAccessPreset), it cannot create or edit users, access tokens or two-factor elevation settings",
				},
			},
		},
		Methods: []MethodCapability{
			{
				Method:      "GET",
				Path:        "/api/users/me/current-api-key",
				Access:      "API key authentication",
				Description: "Inspect the API key used for the current request. Returns accessPreset, temporaryAccessPreset, temporaryAccessExpiresAt, and effectiveAccessPreset.",
				Example:     `curl "https://portainer.example.com/api/users/me/current-api-key" -H "X-API-Key: TOKEN"`,
			},
			{
				Method:      "POST",
				Path:        "/api/users/me/tokens/{keyID}/elevation",
				Access:      "API key authentication with any active preset; the token owner must have enabled two-factor elevation (Account → Access tokens)",
				Description: "Self-service elevation: the token that signs the request gets the manage preset until temporaryAccessExpiresAt (30 minutes or 1 hour). keyID is the id returned by GET /api/users/me/current-api-key. code is a 6-digit TOTP code the owner reads from their authenticator app, or one of the owner's one-time recovery codes. Each code works once and stays valid for about 90 seconds; five invalid codes lock the token for an hour (429). Every attempt is recorded in the activity log (action access_token_elevation). While elevated the token still cannot manage users, access tokens or two-factor settings. A 403 whose message names the access preset means: ask the owner for a fresh code.",
				Body: map[string]string{
					"code":     "Required. 6-digit TOTP code or a recovery code.",
					"duration": "Required. 30m or 1h.",
				},
				Example: `curl -X POST "https://portainer.example.com/api/users/me/tokens/7/elevation" -H "X-API-Key: TOKEN" -H "Content-Type: application/json" -d '{"code":"123456","duration":"30m"}'`,
			},
			{
				Method:      "GET",
				Path:        "/api/users/me/totp",
				Access:      "Authenticated (token owner, from the UI)",
				Description: "Two-factor elevation status of the current user: enabled and recoveryCodesRemaining.",
				Example:     `curl "https://portainer.example.com/api/users/me/totp" -H "X-API-Key: TOKEN"`,
			},
			{
				Method:      "POST",
				Path:        "/api/users/me/totp/setup",
				Access:      "Authenticated (token owner, from the UI)",
				Description: "Start enabling two-factor elevation: returns a new base32 secret (or validates the one supplied in body.secret, so one authenticator entry can serve several instances) and the otpauth:// uri to show as a QR code. Finish with POST /api/users/me/totp/confirm.",
				Body:        map[string]string{"secret": "Optional base32 setup key; empty generates a new secret."},
				Example:     `curl -X POST "https://portainer.example.com/api/users/me/totp/setup" -b cookies -H "Content-Type: application/json" -d '{}'`,
			},
			{
				Method:      "POST",
				Path:        "/api/users/me/totp/confirm",
				Access:      "Authenticated (token owner, from the UI)",
				Description: "Finish enabling two-factor elevation by confirming a code generated from the setup secret. Returns the one-time recoveryCodes exactly once.",
				Body:        map[string]string{"secret": "Secret from setup.", "code": "Current 6-digit code."},
				Example:     `curl -X POST "https://portainer.example.com/api/users/me/totp/confirm" -b cookies -H "Content-Type: application/json" -d '{"secret":"JBSWY3DPEHPK3PXP","code":"123456"}'`,
			},
			{
				Method:      "DELETE",
				Path:        "/api/users/me/totp",
				Access:      "Authenticated (token owner, from the UI)",
				Description: "Disable two-factor elevation and delete the secret and recovery codes. Running elevations are not affected.",
				Example:     `curl -X DELETE "https://portainer.example.com/api/users/me/totp" -b cookies`,
			},
			{
				Method:      "GET",
				Path:        "/api/endpoints/{id}/docker/{version}/swarm",
				Access:      "Power, Manage",
				Description: "Inspect the Swarm cluster of an environment. The ID field of the response is the SwarmID required to create Swarm stacks.",
				Example:     `curl "https://portainer.example.com/api/endpoints/1/docker/1.43/swarm" -H "X-API-Key: TOKEN"`,
			},
			{
				Method:      "POST",
				Path:        "/api/stacks/create/standalone/string",
				Access:      "Manage, Admin",
				Description: "Create a standalone compose stack from inline content. Requires the endpointId query parameter. Stack creation only exists under /api/stacks/create/{type}/{method}; POST /api/stacks is the list route and answers 405.",
				Body: map[string]string{
					"Name":             "Stack name.",
					"StackFileContent": "Compose file content.",
					"Env":              "Optional array of {name, value}.",
				},
				Example: `curl -X POST "https://portainer.example.com/api/stacks/create/standalone/string?endpointId=1" -H "X-API-Key: TOKEN" -H "Content-Type: application/json" --data '{"Name":"demo","StackFileContent":"services:\n  web:\n    image: nginx:alpine","Env":[]}'`,
			},
			{
				Method:      "POST",
				Path:        "/api/stacks/create/swarm/string",
				Access:      "Manage, Admin",
				Description: "Create a Swarm stack from inline content. Requires the endpointId query parameter and SwarmID in the body from GET /api/endpoints/{id}/docker/{version}/swarm.",
				Body: map[string]string{
					"Name":             "Stack name.",
					"StackFileContent": "Compose file content.",
					"SwarmID":          "Swarm cluster ID from GET /api/endpoints/{id}/docker/{version}/swarm.",
					"Env":              "Optional array of {name, value}.",
				},
				Example: `curl -X POST "https://portainer.example.com/api/stacks/create/swarm/string?endpointId=1" -H "X-API-Key: TOKEN" -H "Content-Type: application/json" --data '{"Name":"demo","StackFileContent":"services:\n  web:\n    image: nginx:alpine","SwarmID":"swarm-id-from-swarm-inspect","Env":[]}'`,
			},
			{
				Method:      "PUT",
				Path:        "/api/stacks/{id}",
				Access:      "Manage, Admin",
				Description: "Update a standalone or swarm stack. StackFileContent is required; optional Env, Prune, RepullImageAndRedeploy and Webhook.",
				Body: map[string]string{
					"StackFileContent":       "New compose file content.",
					"Env":                    "Optional array of {name, value}.",
					"Prune":                  "Boolean. Prune services that are no longer in the compose file (swarm).",
					"RepullImageAndRedeploy": "Boolean. Force image pull and redeploy.",
					"Webhook":                "UUID string that enables the public redeploy webhook (generate a valid unique UUID, for example with uuidgen; a boolean is rejected). Stored in AutoUpdate.Webhook of GET /api/stacks/{id}; empty removes the webhook.",
				},
			},
			{
				Method:      "POST",
				Path:        "/api/stacks/{id}/forceupdate",
				Access:      "Power, Manage",
				Description: "Re-pull images and redeploy a file-based standalone compose or swarm stack from its stored definition. The endpoint accepts no request body and cannot change the stack file. Returns 400 for git-based, Kubernetes or inactive stacks and 409 while another deployment of that stack is running.",
				Example:     `curl -X POST "https://portainer.example.com/api/stacks/10/forceupdate" -H "X-API-Key: TOKEN"`,
			},
			{
				Method:      "PUT",
				Path:        "/api/endpoints/{id}/forceupdateservice",
				Access:      "Power, Manage",
				Description: "Force update a Docker Swarm service. Set pullImage to true to pull the same tag again, for example latest.",
				Body: map[string]string{
					"serviceID": "Docker service ID or name.",
					"pullImage": "Boolean. If true, remove the image digest and query the registry during service update.",
				},
				Example: `curl -X PUT "https://portainer.example.com/api/endpoints/1/forceupdateservice" -H "X-API-Key: TOKEN" -H "Content-Type: application/json" --data '{"serviceID":"app_web","pullImage":true}'`,
			},
			{
				Method:      "GET",
				Path:        "/api/endpoints/{id}/containers/{containerId}/logs/text",
				Access:      "Read-only, Power, Manage",
				Description: "Export container logs as plain text: Docker stream headers removed, optional server-side grep (Go regular expression with ignoreCase and context), since/until/tail passed to Docker, maxLines cap. Streamed and gzipped when accepted, so multi-gigabyte logs download without loading them into memory. Same container access check as the Docker proxy: an inaccessible container is 404.",
				Example:     `curl -H "X-API-Key: TOKEN" "https://portainer.example.com/api/endpoints/1/containers/app_web/logs/text?grep=error&context=3" -o app.log`,
			},
			{
				Method:      "POST",
				Path:        "/api/stacks/webhooks/{webhookID}",
				Access:      "Public webhook secret URL",
				Description: "Redeploy a file-based stack with image pull. Accepted calls are throttled to one run per 10 minutes per stack webhook.",
			},
			{
				Method:      "GET",
				Path:        "/api/useractivity/logs",
				Access:      "Admin",
				Description: "List audited user activity: stack create/update/delete/redeploy, public webhook redeploy, service force update, and image pulls/imports through the Docker proxy. Actions made with an API key are attributed via the apiKey and apiKeyId fields. Query parameters: offset, limit, sortBy (Context, Action, Timestamp, Username), sortDesc, keyword, after, before (unix seconds). The payload field is base64-encoded JSON.",
				Example:     `curl "https://portainer.example.com/api/useractivity/logs?sortDesc=true&limit=50" -H "X-API-Key: TOKEN"`,
			},
			{
				Method:      "GET",
				Path:        "/api/useractivity/logs.csv",
				Access:      "Admin",
				Description: "Export the same activity log query as a CSV attachment.",
				Example:     `curl "https://portainer.example.com/api/useractivity/logs.csv?keyword=image_pull" -H "X-API-Key: TOKEN" -OJ`,
			},
			{
				Method:      "PUT",
				Path:        "/api/users/{id}/tokens/{keyID}",
				Access:      "Restricted",
				Description: "Update an API token access preset.",
				Body: map[string]string{
					"accessPreset":             "One of disabled, read_only, power, manage.",
					"temporaryAccessPreset":    "Optional. One of disabled, read_only, power, manage; applied instead of accessPreset until temporaryAccessExpiresAt when it ranks above accessPreset.",
					"temporaryAccessExpiresAt": "Optional unix seconds in the future; together with temporaryAccessPreset enables temporary elevation. GET /api/users/me/current-api-key returns effectiveAccessPreset.",
				},
			},
			{
				Method:      "POST",
				Path:        "/api/endpoints/{id}/docker/{version}/containers/{containerID}/exec",
				Access:      "Power, Manage",
				Description: "Create a Docker exec session. Power tokens require container label portainer.infopark.power.exec=true and runtime safety checks.",
			},
		},
		MCP: MCPCapability{
			URL:         "/api/mcp",
			Transport:   "MCP streamable HTTP (stateful sessions, Mcp-Session-Id)",
			Auth:        "X-API-Key header or Authorization: Bearer <jwt>; cookie sessions are refused. Every active preset may connect; each tool is executed as a REST request and the preset is enforced per tool.",
			Session:     "Idle sessions expire after 2h. select_environment(environment_id) stores the environment for the session so the other tools can omit endpoint_id; a session belongs to the user that opened it.",
			Description: "Thin facade over the REST API: tools call the same routes with the caller's credentials, so preset hints, Docker proxy safety checks and the activity log apply unchanged. Errors carry the REST status and message.",
			Tools: []string{
				"list_environments",
				"select_environment(environment_id) - remember the environment for this session",
				"current_key - accessPreset / effectiveAccessPreset of the calling token",
				"elevate_token(code, duration: 30m|1h) - two-factor self-service elevation to manage",
				"list_containers(all?, endpoint_id?)",
				"container_action(container, action: start|stop|restart|pause|unpause|kill, endpoint_id?)",
				"get_container_logs(container, tail?, grep?, ignore_case?, endpoint_id?) - plain text, server-side grep",
				"exec_in_container(container, command, endpoint_id?) - stdout, stderr, exit_code; Power tokens need the portainer.infopark.power.exec=true label",
				"list_stacks",
				"get_stack_file(stack_id, endpoint_id?)",
				"deploy_compose_stack(name, compose_file, endpoint_id?)",
				"stack_status(stack_id, endpoint_id?)",
				"stack_action(stack_id, action: start|stop|forceupdate, endpoint_id?)",
				"delete_stack(stack_id, endpoint_id?)",
				"list_services(endpoint_id?)",
				"update_service_image(service, image, endpoint_id?)",
			},
		},
		DockerProxy: []DockerProxyCapability{
			{
				Method:      "POST",
				Path:        "/api/endpoints/{id}/docker/{version}/containers/{containerID}/restart",
				Access:      "Power, Manage",
				Description: "Restart a Docker container through Portainer's Docker proxy.",
			},
			{
				Method:      "POST",
				Path:        "/api/endpoints/{id}/docker/{version}/containers/{containerID}/start",
				Access:      "Power, Manage",
				Description: "Start a Docker container through Portainer's Docker proxy.",
			},
			{
				Method:      "POST",
				Path:        "/api/endpoints/{id}/docker/{version}/containers/{containerID}/stop",
				Access:      "Power, Manage",
				Description: "Stop a Docker container through Portainer's Docker proxy.",
			},
			{
				Method:      "POST",
				Path:        "/api/endpoints/{id}/docker/{version}/containers/{containerID}/kill",
				Access:      "Power, Manage",
				Description: "Kill a Docker container through Portainer's Docker proxy.",
			},
			{
				Method:      "POST",
				Path:        "/api/endpoints/{id}/docker/{version}/containers/{containerID}/pause",
				Access:      "Power, Manage",
				Description: "Pause a Docker container through Portainer's Docker proxy.",
			},
			{
				Method:      "POST",
				Path:        "/api/endpoints/{id}/docker/{version}/containers/{containerID}/unpause",
				Access:      "Power, Manage",
				Description: "Unpause a Docker container through Portainer's Docker proxy.",
			},
			{
				Method:      "POST",
				Path:        "/api/endpoints/{id}/docker/{version}/containers/{containerID}/exec",
				Access:      "Power, Manage",
				Description: "Create an exec session. Power requires label portainer.infopark.power.exec=true and denies privileged containers, docker.sock, dangerous host mounts, and SYS_ADMIN.",
			},
			{
				Method:      "POST",
				Path:        "/api/endpoints/{id}/docker/{version}/exec/{execID}/start",
				Access:      "Power, Manage",
				Description: "Start an exec session. Power re-checks the exec target container before starting.",
			},
			{
				Method:      "POST",
				Path:        "/api/endpoints/{id}/docker/{version}/exec/{execID}/resize",
				Access:      "Power, Manage",
				Description: "Resize an exec session. Power re-checks the exec target container.",
			},
		},
		Notes: []string{
			"This document is intentionally compact for offline agents and local LLMs.",
			"Stack create/update/delete/redeploy, service force update, and image pulls are recorded in the activity log (GET /api/useractivity/logs) with the acting user and API key attribution.",
			"Stack creation is only available at POST /api/stacks/create/{type}/{method}; POST /api/stacks is the list route and returns 405. The full agent cookbook with every route is at GET /llms.txt and the complete OpenAPI 2.0 specification at GET /api/docs/openapi.yaml.",
			"Do not call generic Docker service update with Power tokens; use /api/endpoints/{id}/forceupdateservice instead.",
			"Power tokens cannot edit stack files with PUT /api/stacks/{id}; for file-based compose and swarm stacks use POST /api/stacks/{id}/forceupdate, which redeploys the stored definition.",
			"Stack webhook ids are stored in AutoUpdate.Webhook of GET /api/stacks/{id} (empty for callers who cannot update the stack); there is no top-level Webhook field on the stack object.",
			"The Docker proxy log routes return the multiplexed Docker stream; for plain text, a server-side grep or the complete log use /api/endpoints/{id}/containers/{containerId}/logs/text.",
			"A failed PUT /api/stacks/{id} deploy keeps the submitted StackFileContent as the stored file (GET /api/stacks/{id}/file) instead of rolling it back; fix the content and PUT again.",
			"Routes that only support the fork UI (/api/remote_portainers/*, /api/system/self-update/*) have no Swagger annotation, are not in the OpenAPI spec and are not listed here; their methods, paths and bodies are in the Fork extras section of llms.txt. The discovery routes /llms.txt, /api/docs/openapi.yaml and /api/system/fork-capabilities are likewise outside the OpenAPI spec.",
			"Power token Docker exec checks are performed at request time against the current container inspect data, not from a cached allowlist.",
			"Docker proxy request and response bodies follow the Docker Engine API for the selected API version.",
			"External documentation links may be unreachable in offline organizations.",
		},
	}
}
