# Active Overlay Branches

Base branch: `base/portainer-2.45.5` (upstream tag `2.45.5`, commit `93a0aa075`).

Upstream release source: upstream tag `2.45.5` (latest 2.45 LTS patch, 2026-12-09). Previous base: `base/portainer-2.45.1` (tag `2.45.1`, `bcfb8d279`), migrated 2026-12-13; pre-migration deploy backup: `backup/deploy-before-2.45.5-rebuild`, and every pre-migration topical branch tip is kept under `refs/backup/pre-2.45.5/<branch>`.

`base/portainer-2.45.5` must point exactly at upstream tag `2.45.5`.
Ordinary fork overlay branches must be based on that release base.

Deployment branch: `deploy`.

Remote:

- `fork`: `https://github.com/InfoParkPro/portainer.git`
- `upstream`: `https://github.com/portainer/portainer.git` fetch-only

## Base Migration

Current status: `deploy` is assembled from `base/portainer-2.45.5` plus the
listed overlay branches (fork version `2.45.12`). Every topical branch was
rebased onto the new base on 2026-12-13; before that most of them still sat on
older upstream commits (`716414662`, `2459ef57e`, `4097b69bc`, `459d526a6`).
Stacked branches: `local/remote-portainer-create-form-fix` on
`local/remote-portainer-api-token`; `local/api-token-temporary-elevation`,
`local/api-token-power-service-update` and `local/audit-log` on
`local/api-token-access-presets`; `local/api-token-totp-elevation` on
`local/api-token-temporary-elevation` and merges `local/audit-log`;
`local/mcp-facade` on `local/api-token-totp-elevation` (its tools call the
TOTP elevation, the logs text export and the stack force-update routes that
live in sibling branches);
`local/power-stack-forceupdate` on `local/api-token-power-service-update` and
merges `local/stack-webhooks`.

## Branches

| Branch | Purpose | Current commit | Included in `deploy` |
|---|---|---:|---|
| `local/remote-portainer-api-token` | Adds Remote Portainer records managed with manually pasted API tokens; supports listing, editing, updating remote stacks through the remote Portainer API, and formats the remote list updated timestamp. | `a1481dbdb` | Yes, equivalent deploy commits `6c1924e7b`, `d549a6f8d` |
| `local/hide-business-upsell` | Hides the "Upgrade to Business Edition" sidebar banner behind `PORTAINER_HIDE_BUSINESS_UPSELL=true` and brands CE UI surfaces as Portainer InfoPark Edition. | `f153a5dd2` | Yes, equivalent deploy commits `47b879355`, `6b7a79f5f` |
| `local/ci-deploy` | Adds GitHub Actions build for `deploy` and publishes only `ghcr.io/infoparkpro/portainer:latest`; final `deploy` assembly keeps the lockfile valid for the assembled 2.45 tree. Runs `build/check_version.sh` before building: the fork version must be identical in `portainer.APIVersion`, `package.json`, the swag `@version` annotation in `handler.go`, `api/docs/openapi.yaml`, `api/docs/swagger.yaml`, and the migration test fixture (`SchemaVersion` and `kubectl-shell` tag), otherwise the build fails with a per-location report. | `5b8d21d92` | Yes, equivalent deploy commits `a73ecc3ec`, `2bdbeeea7`, `429f78eee`, `f43127bfa`; the lockfile refresh is the deploy integration commit `b5a52c13f` |
| `local/remote-portainer-create-form-fix` | Fixes Add Remote Portainer form staying in a loading state on new records. Stacked on `local/remote-portainer-api-token`; until the 2.45.5 migration it carried an old deploy snapshot with merge commits. | `431ddcc03` | Yes, equivalent deploy commit `18faec0b7` |
| `local/service-task-actions` | Adds service task quick actions for container exec and force remove. | `f00154d9b` | Yes, equivalent deploy commit `d3d287a76` |
| `local/api-token-access-presets` | Adds API token presets: disabled, read-only, power, and manage. | `f720842b8` | Yes, equivalent deploy commit `1751008bf` |
| `local/api-token-temporary-elevation` | Stacked on `local/api-token-access-presets`. Adds temporary API token elevation with stored expiry, UI quick buttons for Manage access, request-time effective preset checks, `effectiveAccessPreset` in token API responses, and a current API-key inspection endpoint. | `5b176db1a` | Yes, equivalent deploy commits `edb80a865`, `7af603f99`, `d08872bd8` |
| `local/api-token-totp-elevation` | Stacked on `local/api-token-temporary-elevation` and merges `local/audit-log` (it records elevation attempts). Two-factor self-service elevation of access tokens: `api/internal/totp` (RFC 6238, SHA-1, 6 digits, 30 s step, ±1 step skew), `GET`/`DELETE /api/users/me/totp`, `POST /api/users/me/totp/setup` (accepts an own base32 secret so one authenticator entry can serve several instances), `POST /api/users/me/totp/confirm` (issues 8 one-time recovery codes, stored as SHA-256 digests), and `POST /api/users/me/tokens/{keyID}/elevation {code, duration: 30m\|1h}` — allowed for every active preset, each code time step usable once, five invalid codes per 15 minutes lock the token for an hour (429, in-memory), every attempt goes to the activity log. While a token is manage only through a temporary elevation the bouncer refuses user, access-token and two-factor management routes, and preset denials name the preset and the elevation endpoint. Account → Access tokens gets a "Two-factor elevation" card (QR via `qrcode.react`, recovery codes shown once, disable). | `37496b3bc` | Yes, equivalent deploy commits `16dfec3f8`, `5833d64ae`, `c699af66a` |
| `local/mcp-facade` | Stacked on `local/api-token-totp-elevation`. MCP endpoint `POST /api/mcp` (streamable HTTP, stateful sessions, `github.com/modelcontextprotocol/go-sdk` v1.9.1 — the only new Go dependency) with 16 curated tools: environments (list/`select_environment`), containers (list/actions/logs/exec), stacks (list/file/deploy/status/actions/delete), services (list/image update), `current_key` and `elevate_token`. Every tool is a thin wrapper that calls the REST API through the main router with the caller's `X-API-Key` or bearer token, so presets, Docker proxy safety checks and the activity log apply unchanged and a refused tool keeps the REST message; the endpoint is allowed for every active preset because the preset is enforced per tool. Sessions (2 h idle) keep the selected environment and are bound to the user that opened them; cookie sessions are refused (CSRF). Measured on the agent bench: the same 7-step task takes 2–3× less time and 20–40 % less context than REST + `llms.txt`. | `f637cb6c8` | Yes, equivalent deploy commit `57b5066ff` (handler.go/server.go conflicts resolved by keeping both the remote-Portainer and MCP lines) |
| `local/api-token-power-service-update` | Stacked on `local/api-token-access-presets`. Extends Power API-token preset to allow safe service force update through `PUT /api/endpoints/{id}/forceupdateservice` and restricted Docker exec for labelled safe containers, including websocket exec target rechecks and ResourceControl-independent create/start/resize after safety validation. Exec safety checks compare only host-side mount sources: container-internal mount targets are ignored, volume/tmpfs/image sources are daemon-managed, and denials log reasons at debug level. | `99ebf74dc` | Yes, equivalent deploy commits `c67bdbe6d`, `1f31d83da`, `26162feca`, `ed7a2c931`, `c2dfae407`, `52e18ace1` |
| `local/hide-stack-migration-form` | Hides stack migration/duplication form by default behind a Migration button. | `74a7ed788` | Yes, equivalent deploy commit `aa56967d0` |
| `local/stack-services-refresh-button` | Adds a manual Refresh action to the services table so stack service/task status can be refreshed without enabling auto-refresh; refetches active stack service/task queries directly to avoid stale cached status. | `6619e61c2` | Yes, equivalent deploy commits `d4c83e124`, `ffb3c3370` |
| `local/keep-failed-stack-edits` | Keeps the edited Compose/Swarm stack file after an update deploy fails, so editor changes are not lost when image pull or deploy fails. Upstream 2.45.5 `Test_updateStack_postDeploy_StackFile` expects a failed compose deploy to restore the old file; the branch flips that case to keep the new file. | `d52e4bcb6` | Yes, equivalent deploy commit `069fd5322` |
| `local/stack-webhooks` | Enables ordinary stack webhooks in the fork: file-based stacks can store webhook IDs, public webhook calls redeploy the saved stack with image pull, and each webhook is throttled to one accepted run per 10 minutes. The stack editor reads the saved webhook ID from `AutoUpdate.Webhook` (the stack API has no top-level `Webhook` field), so the switch stays on and the webhook URL is kept instead of being replaced on every editor save. `a2f9d91a4` adapts the webhook tests to the 2.45.5 signatures (`setGeneralInfo`, four-value `updateStackInTx`, `NewHandler` teardown argument), replacing the deploy-only `f661d4218`. | `a2f9d91a4` | Yes, equivalent deploy commits `1d6ae0c1c`, `e49931dcb`, `7f1576f22`, `251c28075` |
| `local/self-update-helper` | Adds a Settings panel and backend helper mode for self-updating plain Docker Portainer containers; blocks Swarm service and Compose deployments; discovers the active container safely, prevents concurrent helpers, and preserves rollback state. | `e786d7603` | Yes, equivalent deploy commits `58a2d592c`, `6689aab5e` |
| `local/published-port-link-menu` | Replaces direct Published Ports links with a menu of current host, environment URL, and published host targets, each with copy, HTTP, and HTTPS actions. | `c73b91d3d` | Yes, equivalent deploy commit `eef507ebc` |
| `local/llms-capabilities` | Adds offline LLM discovery through `/llms.txt` (full HTTP-only API cookbook covering auth, Docker proxy operations, stacks, edge, kubernetes, registries, users, templates, webhooks, settings, and fork extras) and machine-readable fork capabilities through `/api/system/fork-capabilities`, serves the embedded OpenAPI 2.0 spec at `GET /api/docs/openapi.yaml`, including Power-token exec safety rules and current API-key discovery. `262ba5610` makes llms.txt and fork-capabilities cover every fork route (power stack force update, remote Portainer inspect/test/stacks sub-routes, temporary token elevation, stack webhook UUID semantics, kept edited file after a failed deploy). This branch is the only owner of `api/internal/forkdocs/*`: `5d175cb93` owns the activity log entries, `a01cbb085` keeps UI-only routes (remote Portainer, self-update) out of `fork-capabilities` and in `## Fork extras` of llms.txt, `0dfb0c540` carries the embedded OpenAPI spec regenerated from the assembled 2.45.12 tree, `738c926d3` documents the container logs text export, `dbc4b7a44` carries the spec regenerated from the 2.45.13 tree and `138d28244` the 2.45.14 one. `738c926d3` also points the Docker logs line of llms.txt at the export route. | `9a6dc1883` | Yes, equivalent deploy commits `5ebc87ae4`, `93c42d0f5`, `d8bb106ce`, `2f230dd27`, `0ea24de8f`, `74612fa8f`, `f595898b5`, `28d5bae14`, `af9359a87`, `07fa58268`, `3687ab250`, `b73a3f6bc`, `774d79166`, `94012407e`, `d21ed285c` |
| `local/swarm-task-health` | Shows container health status for Swarm stack/service tasks when a related container is available, including ordinary Docker socket endpoints. | `77b15a482` | Yes, equivalent deploy commit `d291156f2` |
| `local/docker-config-registry-auth-prune` | Rebuilds Docker CLI inline registry auths from the current Portainer registry list for each stack operation so stale auths from `/data/docker_config/config.json` are not reused after registries are deleted. | `c51ed976c` | Yes, equivalent deploy commit `733fedfdd` |
| `local/browser-tab-title` | Updates the browser tab title from the current page header context and environment name, so stack/container pages are distinguishable across tabs. `272e15884` renders the PageHeader tests under `UserProvider` with an absolute breadcrumb link, as the 2.45.5 PageHeader requires. | `272e15884` | Yes, equivalent deploy commits `48e12ae10`, `835a760ea`, `c7df2fccc` |
| `local/auth-login-race-fix` | Retries the immediate post-login `/api/users/me` request once on `401` to tolerate browser/proxy cookie timing races without changing ordinary authenticated request handling; upstream 2.45.0 also includes `fix(login): handle same path RETURN_URL to avoid hung login`. | `7dadbac37` | Yes, equivalent deploy commit `4658d0e12` |
| `local/belief-map-gitignore` | Ignores local `.belief_map*` code-search artifacts so generated architecture maps can stay in the workspace without entering git status. | `5dde2d9a6` | Yes, equivalent deploy commit `df8f7b3d3` |
| `local/compose-on-swarm-create` | Lets Swarm Docker endpoints create either Swarm stacks or Compose stacks from the create-stack UI; Compose mode uses the standalone stack API while keeping Swarm as the default. | `0440b3da5` | Yes, equivalent deploy commit `9563e933b` |
| `local/fix-current-password-autocomplete` | Marks the access-token confirmation password as the current password so browser password managers can autofill it. | `7864acfee` | Yes, equivalent deploy commit `4119294c2` |
| `local/fix-image-export-query-params` | Serializes image export names as repeated Docker API query parameters so exported archives contain the selected images. | `ff1743af9` | Yes, equivalent deploy commit `cb7b8a965` |
| `local/improve-log-viewer-ui` | Improves Docker log viewing with collapsible settings, quick filtering, copy/download actions, horizontal scrolling, and responsive heights. Its changes to the AngularJS `log-viewer` component are superseded on `deploy` by `local/log-viewer-react` (the cherry-pick drops them); what remains in use is the build log layout in `buildimage.html` and the `.log_viewer` scrolling CSS. | `d00f7ec07` | Yes, equivalent deploy commit `9b4cf4b24` |
| `local/audit-log` | Enables the CE activity log UI and adds a local audit backend: stack create/update/delete/git redeploy, public stack webhook redeploy, service force update, and docker image pull/import are recorded with endpoint context, acting user, and API key attribution; admin-only list and CSV API at `/api/useractivity/logs`. Stacked on `local/api-token-access-presets` (the audit records read `TokenData.APIKeyID`). Until the 2.45.5 migration it was cut from an old `deploy` and carried a stale copy of `api/internal/forkdocs/*`; that copy is gone and the entries live in `local/llms-capabilities`. | `f430ab545` | Yes, equivalent deploy commit `af6b5147a` |
| `local/power-stack-forceupdate` | Adds `POST /api/stacks/{id}/forceupdate`: redeploys the stored definition of a file-based compose or swarm stack with image pull, with no way to change the stack file; allowed for Power and Manage API tokens. Hardened by an external review: endpoint authorization runs before stack property checks (no metadata oracle), inactive stacks are rejected inside an atomic claim transaction that also prevents duplicate concurrent deploys, the synchronous deploy is bounded by a 15 minute timeout, registry reads happen before the claim so failures cannot strand a stack in Deploying, and the stack author falls back to the creator when the last editor was deleted. At assembly the round-2 test uses `DeployComposeErr` instead of `DeployErr`, because `local/keep-failed-stack-edits` defines per-type errors on the test deployer; `e8d6f9a54` passes the teardown service to `NewHandler`. | `e8d6f9a54` | Yes, equivalent deploy commits `f64c867ed`, `3892875c4`, `a4de100d0`, `0b33a805c`, `e94c7f27e`, `6c26a44a4`, `258538900`; the branch merges `local/stack-webhooks`, which deploy already contains through `local/stack-webhooks` |
| `local/container-logs-text-export` | Adds `GET /api/endpoints/{id}/containers/{containerId}/logs/text`: streams the logs of a container as a plain text attachment with the Docker stream headers removed, server-side `grep` (Go regular expression, `ignoreCase`, `context`), `since`/`until`/`tail` passed to Docker, `timestamps` and a `maxLines` cap; chunked, flushed while Docker reads and gzipped when accepted, so multi-gigabyte logs download or search without loading them into memory. Access is the Docker proxy check (`ResolveAccessibleContainerID`): read-only and power tokens are allowed, an inaccessible container is 404. | `16f2d0acc` | Yes, equivalent deploy commit `6764a3484` |
| `local/log-viewer-react` | Stacked on `local/container-logs-text-export`. Migrates the container, service and task log views to React (`containerLogView`, `serviceLogsView`, `taskLogsView`) and deletes the AngularJS `log-viewer` component, its three views and the `ContainerService`/`ServiceService`/`TaskService.logs` wrappers. The viewer demuxes the Docker stream properly, reloads on Lines/Fetch change and has a Refresh button; auto-refresh fetches only the lines newer than the last one and schedules the next update after the previous completed (no stacked requests, paused in hidden tabs); Load earlier lines pages backwards with `until`; off-screen lines are not rendered (`content-visibility`); search with match count, Errors only filter, wrap, timestamps, selection with copy, Download visible and Download full log (the text export route). `b9d0b6b26` is the UX pass after a browser check: compact one-row toolbar, Export menu in the page header, time column, colored levels, click/shift selection, new-lines pill, duplicate collapsing, remembered settings, fullscreen (the server now sends `fullscreen=(self)`). | `2290f5dbc` | Yes, equivalent deploy commits `41ecae0ae` (the modify/delete conflict on the AngularJS log viewer files is resolved by deletion), `997b7c5bf` (the app.css conflict with `local/improve-log-viewer-ui` keeps `overflow: auto` and the fork's border radius), `6156cc4dc` (`2290f5dbc` opens the Export menu right-aligned so it stays inside the page; found on a real instance) |
| `local/meta` | Repository workflow docs: `AGENTS.md`, `fork-overlay-workflow.md`, `BRANCHES.md`. | `HEAD` | No |

## Obsolete Branches

| Branch | Status |
|---|---|
| `local/remote-portainer-date-format` | Merged into `local/remote-portainer-api-token` (pre-migration commit `887954c16`, rebased as `a1481dbdb`); not rebased onto 2.45.5, can be deleted after push. |

## Deploy Contents

`deploy` currently includes:

- Base Portainer release `2.45.5` (117 upstream commits over 2.45.1, mostly
  security fixes: Docker proxy Podman bypasses, agent-native routes admin-only,
  JWT HMAC-SHA384 and SHA-384 API key digests, CSP, resource-control checks on
  gpus/network/container routes, stricter stack validator). The fork version is
  whatever `portainer.APIVersion` says on `deploy` (last bump: `2.45.15` in
  `1db667603`, all seven locations in sync); this line is reference only,
  `deploy` is the source of truth.
- 2026-12-13 assembly integration commits: `b5a52c13f` refreshes the pnpm
  lockfile checksum for the 2.45.5 tree (pnpm 10.26 refuses a frozen install
  without `pnpmfileChecksum`), `b3e1c9a39` regenerates `api/docs/*` from the
  handler annotations, `2f54ecb56` bumps the version.
- Upstream login fix for same-document `RETURN_URL` hung login.
- Remote Portainer API-token management.
- Hidden Business upsell banner.
- Portainer InfoPark Edition branding on CE footer/About surfaces.
- GHCR latest-only image build.
- Fork version metadata consistency check (`build/check_version.sh`) as the
  first step of the deploy build.
- pnpm lockfile valid for the assembled 2.45.5 deploy tree (`b5a52c13f`).
- Webhook builder tests adapted to the 2.45 `setGeneralInfo` signature (now in
  `local/stack-webhooks` as `251c28075`; the deploy-only `f661d4218` is
  superseded).
- `.pnpm-store/` gitignore entry (`f989b43c6`).
- Add Remote Portainer create-form loading fix.
- Service task exec/remove actions.
- API token access presets.
- Power API-token service force update.
- Power API-token stack force update for file-based compose and swarm stacks:
  `POST /api/stacks/{id}/forceupdate` redeploys the stored definition with
  image pull and cannot modify the stack file; hardened endpoint
  authorization order, atomic deploy claim, inactive-stack rejection,
  bounded deploy timeout, and author fallback from review rounds.
- Restricted Power API-token Docker exec for labelled safe containers, with
  create/start/resize independent of ResourceControl after safety validation.
  Safety checks compare only host-side mount sources (container-internal
  targets and daemon-managed volume sources are ignored) and denials carry
  reasons in debug logs and websocket errors. The preset whitelist matches
  the stripped proxy path shapes `/{id}/docker/...` and
  `/{id}/agent/docker/...` that the middleware sees after the
  `/api/endpoints` prefix strip, in addition to the portainer API form.
- Remote Portainer updated-date formatting.
- Hidden stack migration form.
- Manual stack services refresh action with direct refetch of active resource
  queries.
- Failed Compose/Swarm stack deploys keep the edited stack file instead of
  rolling it back.
- Ordinary stack webhooks with a 10 minute throttle; the stack editor keeps
  the saved webhook ID (`AutoUpdate.Webhook`) instead of generating a new one.
- Portainer self-update helper for plain Docker containers with active-container
  discovery, concurrent-update locking, and restart-safe rollback handling.
- Published Ports menu with copy, HTTP, and HTTPS actions.
- Offline LLM discovery through `/llms.txt` (full HTTP-only API cookbook),
  `/api/system/fork-capabilities`, the embedded OpenAPI 2.0 spec at
  `GET /api/docs/openapi.yaml`, and current API-key discovery. `74612fa8f`
  makes llms.txt and fork-capabilities cover every fork route (power stack
  force update, remote Portainer inspect/test/stacks sub-routes, temporary
  token elevation, stack webhook UUID semantics) and `f595898b5` owns the
  activity log entries; `28d5bae14` keeps UI-only routes out of
  `fork-capabilities`; `b3e1c9a39` regenerates `api/docs/swagger.yaml` and
  `api/docs/openapi.yaml` from the handler annotations and `af9359a87`
  refreshes the embedded copy (`make docs-sync-check` passes).
- Swarm task container health status in stack/service task tables.
- Pruning stale Docker CLI inline registry auths during stack operations.
- Browser tab titles with page context and environment name.
- Post-login current-user retry for intermittent `/api/users/me` 401 races.
- Ignored local `.belief_map*` code-search artifacts.
- Compose-stack creation mode on Swarm Docker endpoints.
- Current-password autofill for access-token confirmation.
- MCP server at `POST /api/mcp`: 16 curated tools over the REST API with a
  server-side session (`select_environment`), same `X-API-Key` auth, presets
  enforced per tool (see `local/mcp-facade`).
- Two-factor self-service elevation of access tokens: agents limited to Read or
  Power raise themselves to Manage for 30 minutes or 1 hour with a TOTP or
  recovery code from the token owner; elevated tokens cannot make the
  elevation permanent (no user, token or two-factor management).
- Temporary API token elevation with stored expiry, Manage quick buttons,
  `effectiveAccessPreset` in token API responses, and
  `/api/users/me/current-api-key`.
- Correct Docker image export query serialization.
- Improved Docker log viewer controls and responsive layout.
- Activity log with audit records for stack operations, service force update,
  and image pulls, including user and API key attribution, and admin-only
  list/CSV API at `/api/useractivity/logs` (UI enabled in CE).
- Container logs as plain text: `GET /api/endpoints/{id}/containers/{containerId}/logs/text`
  streams a demuxed, optionally grepped (`grep`, `ignoreCase`, `context`)
  and capped (`maxLines`) export with `since`/`until`/`tail`, gzipped when
  accepted (`6764a3484`).
- React log viewer for container, service and task logs (`41ecae0ae`, `997b7c5bf`): the
  AngularJS viewer is gone; incremental auto-refresh without stacked
  requests, Refresh button, Load earlier lines, search and Errors only
  filters, Download visible and Download full log. Load earlier lines fetches
  the lines before the window by time range (Docker applies tail from the
  end of the log, so until plus tail returns nothing useful) and polling
  passes since as unix seconds.nanoseconds, the only form the daemon
  accepts. Checked in a headless browser against a 24 001 line container:
  10 000 lines render in about 0.5 s, polling every 3 s sends only the
  delta and pauses in hidden tabs, Download full log saves the whole
  export. `997b7c5bf` is the UX pass: one-row toolbar (filter with the `/`
  shortcut, Errors only, Lines, Fetch, View menu, Refresh, fullscreen),
  Copy visible and one Export menu in the page header, status row with
  Load earlier lines, selection bar and the Auto-refresh split button,
  13px monospace lines with a grey time column and colored log levels,
  click/shift/ctrl selection, the "N new lines - Jump to latest" pill,
  duplicate collapsing and settings remembered in the browser; it also
  allows `fullscreen=(self)` in the Permissions-Policy of the index page.
  `07fa58268` documents the export route in llms.txt and
  fork-capabilities, `3687ab250` refreshes the embedded spec.

## Operating Notes

- Do not push without explicit user instruction.
- Do not add new work directly to `deploy`.
- During approved deploy assembly, update deterministic final-tree build
  artifacts such as lockfile checksums directly in `deploy`; do not create a
  standalone topical branch only for those files.
- Bump the fork version only on `deploy`, as the last commit of an assembly,
  in one `chore(deploy): bump version to <version>` commit that updates every
  location checked by `build/check_version.sh`: `APIVersion`, `package.json`,
  `handler.go` `@version`, `api/docs/openapi.yaml`, `api/docs/swagger.yaml`
  (regenerate with `make docs-build docs-validate`), and the migration test
  fixture. Do not bump the version in `local/meta` or in a topical branch.
- 2026-12-06: the `2.45.11` bump (`f985d675b`) also fixed the drift left by
  earlier fork bumps, where `handler.go` `@version` and both API docs stayed at
  the `2.45.1` upstream base.
- 2026-12-13: upstream 2.45.1 to 2.45.5 migration. Every topical branch was
  rebased onto `base/portainer-2.45.5` and `deploy` was rebuilt from the base
  by cherry-picking each branch in the order of the table above; conflicts were
  resolved in the owning branch (upstream token scopes in `bouncer.go`, the
  rewritten Docker proxy container/exec routes in `transport.go`,
  `RedeployWhenChangedFromWebhook`, `postDeploy`/`NewHandler` signatures).
  Verified with `go build ./...`, `go vet`, `go test ./...` (only
  `api/filesystem`, `customtemplates` and `pkg/libstack/compose` fail, and they
  fail the same way on the pristine 2.45.5 tree in this sandbox: root user,
  read-only checkout, no Docker daemon), `pnpm typecheck`, the fork-touched
  vitest files, `pnpm install --frozen-lockfile`, `make docs-build
  docs-validate` and `build/check_version.sh`.
- `DefaultKubectlShellImage` follows `APIVersion`, so the fork version tags
  (`portainer/kubectl-shell:2.45.12`) do not exist upstream; set the
  `KubectlImage` setting to an existing tag when the kubectl shell is needed.
- When a branch is added to `deploy`, update this file in `local/meta`.
- New routes and route behaviour changes are documented per "Documenting API
  Routes" in `fork-overlay-workflow.md`: the Swagger annotation stays with the
  handler in the feature branch; `api/internal/forkdocs/*` is edited only
  through `docs(llms):` commits on `local/llms-capabilities` (agent-facing
  routes get `llms_text.go` and `capabilities.go` entries, UI-only backend
  routes get one line in `## Fork extras` of `llms_text.go`). A deploy assembly
  that touches handlers ends with `make docs-build docs-validate` on `deploy`,
  recorded here.
- For upstream Portainer PR work only, fetch `upstream/develop` temporarily,
  create a short-lived `upstream-pr/<topic>` branch, submit the PR, then delete
  the temporary branch. Do not use it as an overlay base.
