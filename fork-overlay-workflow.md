# Fork Overlay Workflow

This fork follows an overlay workflow. The goal is to keep upstream updates
simple while preserving local changes as small, named branches.

## Branch Roles

- `base/portainer-2.45.1` is the only normal overlay base for this fork. It must
  point exactly at `upstream release tag 2.45.1`.
- `local/<topic>` branches contain private fork changes. One branch equals one
  logical change.
- `deploy` is the runnable overlay branch. It is assembled from the pinned
  upstream base plus finished topical branches.
- `local/meta` contains repository-only documentation such as `AGENTS.md`,
  `fork-overlay-workflow.md`, and `BRANCHES.md`.

## Non-Negotiable Rules

1. Do not work directly on `deploy`.
2. Do not use any non-release upstream branch for ordinary fork overlay work.
3. Do not create topical branches from `deploy`. `deploy` is never a base for
   new work, including temporary fixes.
4. Make every feature/fix in a separate topical branch first, based on
   `base/portainer-2.45.1` unless the user explicitly names another release
   base.
5. Fixes to an existing overlay feature go into that feature's existing
   `local/<topic>` branch, then get re-applied to `deploy`.
6. Verify the topical branch before applying it to `deploy`.
7. Apply finished work to `deploy` only by cherry-pick or merge.
8. Push only after the user explicitly asks for a push.
9. Never reset, rebase, squash, or drop existing `deploy` commits unless the user
   explicitly asks.
10. Keep `BRANCHES.md` updated when adding, removing, or changing overlay
   branches.
11. Do not create a topical branch only for integration artifacts that are
    produced by assembling `deploy`, such as `pnpm-lock.yaml` checksum updates.
    Those fixes belong directly in `deploy` during the approved deploy assembly.

## Normal Change Flow

```bash
git fetch upstream

git checkout -b local/<topic> base/portainer-2.45.1
# edit, test, commit

# only when the user asks to include the finished change in deploy:
git checkout deploy
git cherry-pick <topic-commit>

# only when the user explicitly says to push:
git push fork deploy
```

## Updating From Upstream

```bash
git fetch upstream

git branch -f base/portainer-2.45.1 <ref-to-upstream-2.45.1-tag>

for branch in local/<topic-1> local/<topic-2>; do
  git checkout "$branch"
  git rebase base/portainer-2.45.1
done

git checkout deploy
# Re-apply the verified local branches according to BRANCHES.md.
```

If upstream uses a newer release branch for the current Portainer version,
document the chosen release base in `BRANCHES.md` before rebuilding `deploy`.

## Upstream PR Work

Ordinary fork overlay work must not use `upstream/develop`.

When preparing a PR for `portainer/portainer`, fetch `upstream/develop` only
for that PR, create a short-lived `upstream-pr/<topic>` branch, submit the PR,
then delete the temporary branch. Do not record that branch as a fork overlay
base and do not use it for `deploy`.

## Deploy Branch Policy

`deploy` is not a work branch. It is allowed to contain commits that apply local
branches, but those commits must already exist and be verified on their own
topical branches.

There is one integration exception: while assembling `deploy` from the pinned
release base and verified topical branches, files whose correct content depends
on the final assembled tree may be fixed directly on `deploy`. Examples include
lockfiles, generated checksums, the fork version bump (one `chore(deploy): bump
version to <version>` commit as the last commit of an assembly, updating every
location checked by `build/check_version.sh`; the version is never bumped in
`local/meta` or in a topical branch), or other deterministic build metadata. Keep
these commits narrowly scoped, verify the failing build step, and record them in
`BRANCHES.md`. Do not create a `local/<topic>` branch only for such generated
deploy integration files.

Never run `git checkout -b`, `git switch -c`, or any equivalent branch-creation
command while checked out on `deploy`. If you are on `deploy` and need to make a
fix, first create a `local/<topic>` branch from `base/portainer-2.45.1` or
switch to the existing `local/<topic>` branch that owns the feature.

If a change was accidentally made directly on `deploy`, do not continue building
on that mistake. Create a topical branch for the change, document it in
`BRANCHES.md`, and only then decide how to repair `deploy`.

## Documenting API Routes

Every new route, and every behaviour change of an existing route (new payload
fields, new error codes, a power-preset rule), is documented before it is
applied to `deploy`. The work is split by file ownership:

- The feature's own `local/<topic>` branch carries the handler and its Swagger
  annotation (`@id`, `@summary`, `@description`, `@param`, `@success`,
  `@failure`, `@router`) so the route is part of the OpenAPI spec. Add a
  paragraph to `api/api.md` when the route needs explaining in the spec
  description, as the power presets and the activity log do.
- `api/internal/forkdocs/*` (`llms_text.go`, `capabilities.go`, the embedded
  `swagger.yaml`) exists only on `local/llms-capabilities`; the release base has
  no such package. Its documentation is a separate `docs(llms):` commit on
  `local/llms-capabilities`, never an edit inside another topical branch.
  `local/audit-log` was cut from an old `deploy` and still carries a stale copy
  of these files; take nothing from it.

Routes made for agents and API tokens (fork endpoints, power-preset operations,
token and capability features) go to all three places:

1. The Swagger annotation, in the feature branch (see above).
2. The agent cookbook in `api/internal/forkdocs/llms_text.go`: a line in the
   matching section (stacks, Docker proxy, authentication, ...) and, for fork
   routes, one in `## Fork extras`.
3. `api/internal/forkdocs/capabilities.go`: an entry in `Methods` or
   `DockerProxy`, plus a `Notes` line when a power-preset rule applies.

Routes that only support the fork UI (handlers behind a button, such as remote
Portainer records or the self-update helper) get a single line in
`## Fork extras` of `llms_text.go` with method, path, body and response, so an
agent that meets the route can recognise it. They need no Swagger annotation, no
`api/api.md` paragraph and no `capabilities.go` entry.

The embedded spec `api/internal/forkdocs/swagger.yaml` is generated from the
assembled tree, because only `deploy` has every handler: run `make docs-build`
on a checkout of `deploy`, copy `api/docs/swagger.yaml` over
`api/internal/forkdocs/swagger.yaml` on `local/llms-capabilities`, and commit it
there. Never edit it by hand.
During a deploy assembly run `make docs-build docs-validate` on `deploy` as a
narrow integration commit so `api/docs/swagger.yaml`, `api/docs/openapi.yaml`
and `make docs-sync-check` stay in sync, and record it in `BRANCHES.md`.

Verify with `go test ./api/http/handler/ ./api/http/handler/system/ -run
'Llms|Fork|Capab'`, `pnpm swagger2openapi --warnOnly
api/internal/forkdocs/swagger.yaml -o /tmp/openapi.yaml` and
`pnpm swagger-cli validate /tmp/openapi.yaml`.
