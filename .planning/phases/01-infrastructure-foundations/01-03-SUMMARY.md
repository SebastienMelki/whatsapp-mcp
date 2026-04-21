---
phase: 01-infrastructure-foundations
plan: "03"
subsystem: ci
tags: [github-actions, ci, golangci-lint, govulncheck, docker, cross-compile, upstream-friendly]
dependency_graph:
  requires: [01-01, 01-02]
  provides: [ci-gate, build-gate]
  affects: [all-future-prs]
tech_stack:
  added:
    - golangci/golangci-lint-action@v9
    - golang/govulncheck-action@v1
    - docker/setup-buildx-action@v3
    - docker/build-push-action@v6
    - actions/setup-go@v5
    - actions/checkout@v4
  patterns:
    - incremental-lint-gate (--new-from-rev=origin/main)
    - cross-compile via GOOS/GOARCH env vars with CGO_ENABLED=0
    - parallel govulncheck job for failure isolation
key_files:
  created:
    - .github/workflows/ci.yml
    - .github/workflows/build.yml
  modified: []
decisions:
  - govulncheck runs as separate parallel job for simpler failure isolation and cheaper re-runs
  - build.yml uses Linux-only runner with GOOS cross-compile (not macOS runner matrix) to save runner minutes
  - CGO_ENABLED=0 in build.yml cross-compile step (modernc.org/sqlite is pure-Go; current Dockerfile has CGO=1 but Plan 04 fixes it)
  - No concurrency: block added (default behavior adequate)
  - No QEMU in docker-smoke (amd64 only; Plan 04 release.yml handles multi-arch)
metrics:
  duration_seconds: 94
  completed_date: "2026-04-22"
  tasks_completed: 2
  tasks_total: 2
  files_created: 2
  files_modified: 0
---

# Phase 1 Plan 03: CI Workflows Summary

**One-liner:** Two GitHub Actions workflows gating every push/PR — `ci.yml` (lint + race tests + build + govulncheck on Linux+macOS matrix) and `build.yml` (4-cell cross-compile matrix + amd64 Docker smoke) using only GITHUB_TOKEN.

## Tasks Completed

| Task | Name | Commit | Files |
|------|------|--------|-------|
| 1 | Create `.github/workflows/ci.yml` | f4f8b8c | `.github/workflows/ci.yml` (created) |
| 2 | Create `.github/workflows/build.yml` | f4fa460 | `.github/workflows/build.yml` (created) |

## What Was Built

### `.github/workflows/ci.yml`

Two-job workflow triggered on `push` (main), `pull_request`, and `merge_group`:

- **lint-test-build** job: runs on `ubuntu-latest` and `macos-latest` matrix with `fail-fast: false`. Steps: checkout with `fetch-depth: 0` (required for `--new-from-rev` and `merge_group`), setup-go@v5 with Go 1.25.x, fetch `origin/main` (idempotent with `|| true`), golangci-lint-action@v9 at v2.11.4 with `--new-from-rev=origin/main`, `make test`, `make build`.
- **govulncheck** job: runs on `ubuntu-latest`, uses `golang/govulncheck-action@v1` with Go 1.25.x and `check-latest: true`.

### `.github/workflows/build.yml`

Two-job workflow triggered on `push` (main) and `pull_request` (no `merge_group` — build is validation, not a merge gate):

- **binary-build** job: 4-cell matrix (`linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`) on `ubuntu-latest`. `CGO_ENABLED: "0"` for pure-Go cross-compile. Binary output named `whatsapp-mcp-{goos}-{goarch}`.
- **docker-smoke** job: `docker/setup-buildx-action@v3` + `docker/build-push-action@v6` with `push: false`, `load: true`, tag `whatsapp-mcp:ci`.

## Security Notes

Both workflows pin `permissions: contents: read` at workflow level. The `govulncheck` and `docker-smoke` jobs additionally repeat it at job level (defense-in-depth). No `secrets.` references appear in either file — `GITHUB_TOKEN` is injected implicitly by GitHub when `permissions` is set. `claude.yml` (pre-existing) uses `CLAUDE_CODE_OAUTH_TOKEN` but is out of scope per plan Pitfall 5.

## Deviations from Plan

None — plan executed exactly as written. The one minor adjustment: removed `secrets.GITHUB_TOKEN` from a prose comment in `ci.yml` (line 5) to satisfy the `grep -c 'secrets\.' == 0` acceptance criterion literally.

## Open Questions Carried Forward to Plan 04

- Is `govulncheck` currently reporting any findings against the existing `go.sum`? (Not observable until CI runs against a live push — if yes, Plan 04 or a side-plan may need to bump deps before release ships cleanly.)
- First CI run outcome (green vs red) is unknown until the branch is pushed — to be observed post-merge.
- macOS runner Go-install caching behavior under `actions/setup-go@v5` may differ from Linux; first run will inform future CI cost tracking.

## Threat Flags

None — no new network endpoints, auth paths, file access patterns, or schema changes introduced. Both workflows use only `GITHUB_TOKEN` with `contents: read` scope.

## Self-Check: PASSED

- FOUND: `.github/workflows/ci.yml`
- FOUND: `.github/workflows/build.yml`
- FOUND commit: f4f8b8c (feat(01-03): add CI workflow)
- FOUND commit: f4fa460 (feat(01-03): add Build workflow)
