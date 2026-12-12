# Repository Agent Instructions

This repository is a fork overlay. Follow `fork-overlay-workflow.md` in this
repository before making code or documentation changes.

## Hard Rules

- Do not work directly on `deploy`.
- Do not create topical branches from `deploy`. `deploy` is never a base for
  new work, even for temporary fix branches.
- Do not edit files, commit, or run implementation work while checked out on
  `deploy`, except when explicitly applying already-finished branch commits into
  `deploy` or fixing deterministic integration artifacts produced by the final
  `deploy` assembly.
- Every ordinary fork change starts in a separate topical branch from
  `base/portainer-2.45.0` unless the user explicitly gives a different release
  base. Use one branch per logical change.
- Fixes to an existing overlay feature must be made on that feature's existing
  `local/<topic>` branch, then re-applied to `deploy`.
- Use `local/<topic>` for fork-only/private changes.
- `deploy` is an overlay branch only: it is assembled from
  `base/portainer-2.45.0` plus finished topical branches by cherry-pick or
  merge.
- During an approved `deploy` assembly, update final-tree build artifacts such
  as `pnpm-lock.yaml` checksums directly in `deploy`. Do not create a separate
  `local/<topic>` branch only for those generated integration files.
- When the user asks to add a feature/fix to `deploy`, first make and verify the
  change in its own branch, then apply the finished commit to `deploy`.
- Never push any branch, including `deploy`, unless the user explicitly says to
  push.
- If currently on `deploy` and asked to change something, switch to or create a
  topical branch before editing.
- If `deploy` has local commits ahead of the remote, preserve them. Do not
  reset, rebase, squash, or drop them unless the user explicitly asks.
- For upstream Portainer PR work only, fetch `upstream/develop` temporarily,
  create a short-lived `upstream-pr/<topic>` branch, submit the PR, then delete
  the temporary branch. Do not use that branch for fork overlay work.
- Every new route or route behaviour change is documented before it reaches
  `deploy`, following "Documenting API Routes" in `fork-overlay-workflow.md`:
  the Swagger annotation stays with the handler in the feature's topical branch;
  `api/internal/forkdocs/*` (`llms_text.go`, `capabilities.go`, the embedded
  spec) is edited only through `docs(llms):` commits on
  `local/llms-capabilities`. Routes made for agents and API tokens get entries
  there; routes that only support the fork UI get one line in `## Fork extras`
  of `llms_text.go` and nothing else.
- The embedded OpenAPI spec `api/internal/forkdocs/swagger.yaml` is regenerated
  from the assembled tree, never edited by hand, and a deploy assembly ends
  with `make docs-build docs-validate` on `deploy` recorded in `BRANCHES.md`.

## Required Files

- `fork-overlay-workflow.md` explains the local workflow and the API route
  documentation rule.
- `BRANCHES.md` records active overlay branches and what each branch adds.
