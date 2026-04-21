---
phase: 01-infrastructure-foundations
plan: "04"
subsystem: release
tags: [goreleaser, release, ghcr, dockerfile, dependabot, multi-arch, supply-chain, cgo-fix]
dependency_graph:
  requires: ["01-01", "01-02", "01-03"]
  provides: ["goreleaser-release-pipeline", "ghcr-multi-arch-images", "dependabot-supply-chain", "dockerfile-cgo-fix"]
  affects: [".goreleaser.yml", ".github/workflows/release.yml", "Dockerfile", ".github/dependabot.yml"]
tech_stack:
  added: ["goreleaser v2", "goreleaser-action@v7", "docker/setup-qemu-action@v3", "docker/setup-buildx-action@v3"]
  patterns: ["multi-arch Docker manifest via goreleaser dockers + docker_manifests", "CGO_ENABLED=0 pure-Go build", "Dependabot grouped PRs with semver-major separation"]
key_files:
  created:
    - .goreleaser.yml
    - .github/workflows/release.yml
    - .github/dependabot.yml
  modified:
    - Dockerfile
decisions:
  - "CGO_ENABLED=0 throughout goreleaser builds and Dockerfile build stage — matches modernc.org/sqlite pure-Go driver (D-12)"
  - "goreleaser-action@v7 with version ~> v2 constraint — tracks v2.x patches without jumping to v3"
  - "docker_manifests entries each have retry.attempts=5 delay=5s to handle per-arch push/manifest race (Pitfall 4)"
  - "GITHUB_REPOSITORY_OWNER is Actions-native auto-injected env — no manual env wiring needed in release.yml (W-08)"
  - "curl kept in runtime Dockerfile stage — docker-compose.yml healthcheck uses curl -f (Pitfall 6)"
  - "No signs/sboms/brews/nfpms — D-13 excludes supply-chain extras this milestone"
  - "Dependabot groups: minor+patch bundled per ecosystem, major in separate group for deliberate human review"
metrics:
  duration_seconds: 115
  completed_date: "2026-04-21T21:25:36Z"
  tasks_completed: 4
  tasks_total: 4
  files_created: 3
  files_modified: 1
---

# Phase 01 Plan 04: Release Automation and Deps Summary

Goreleaser v2 pipeline with GHCR multi-arch Docker manifest, CGO=0 Dockerfile fix (D-12), and Dependabot supply-chain automation.

## Tasks Completed

| # | Task | Commit | Files |
|---|------|--------|-------|
| 1 | Create .goreleaser.yml | f339119 | `.goreleaser.yml` |
| 2 | Create .github/workflows/release.yml | 5108e49 | `.github/workflows/release.yml` |
| 3 | Edit Dockerfile in place (D-12 CGO fix) | 5423a2b | `Dockerfile` |
| 4 | Create .github/dependabot.yml | 245e9af | `.github/dependabot.yml` |

## What Was Built

### .goreleaser.yml (Task 1)

- v2 schema with `version: 2` integer key
- Single `builds` entry: `CGO_ENABLED=0`, goos=[linux,darwin], goarch=[amd64,arm64] → 4 archives (D-10)
- archives: tar.gz format with LICENSE+README.md
- checksum: sha256
- 2 `dockers` entries (per-arch amd64+arm64), each `use: buildx`, `dockerfile: Dockerfile`
- 2 `docker_manifests` entries (versioned + `:latest`), each with `retry.attempts=5 delay=5s` (Pitfall 4)
- OCI labels: image.source, image.version, image.revision only
- changelog: github / asc / 3 groups (Features, Bug fixes, Others)
- release: draft=false, prerelease=auto
- No signs/sboms/brews/nfpms (D-13)

### .github/workflows/release.yml (Task 2)

- Triggers exclusively on `push: tags: ["v*"]`
- Top-level `permissions: contents: write, packages: write, id-token: write`
- Only `secrets.GITHUB_TOKEN` used — INFRA-06 verified
- Action order: checkout@v4 (fetch-depth=0) → setup-go@v5 (1.25.x) → qemu@v3 → buildx@v3 → login-action@v3 → goreleaser-action@v7
- `version: "~> v2"` constraint for goreleaser; `args: release --clean`
- GITHUB_REPOSITORY_OWNER is Actions-native auto-injected (no manual env wiring, W-08)
- Pitfall 2 first-time GHCR manual toggle documented in file header (non-negotiable per plan)

### Dockerfile edit (Task 3 — D-12 fix)

Before (34 lines) → After (30 lines):

| Change | Before | After |
|--------|--------|-------|
| Build deps | `RUN apk add --no-cache gcc musl-dev` | REMOVED |
| CGO | `CGO_ENABLED=1 go build -o whatsapp-mcp` | `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o whatsapp-mcp` |
| Runtime apk | `ca-certificates sqlite curl tzdata` | `ca-certificates curl tzdata` (sqlite removed) |

- `gcc` and `musl-dev` build deps removed — pure-Go modernc.org/sqlite needs no C toolchain
- `sqlite` apk package removed from runtime — not needed for pure-Go driver
- `curl` retained — docker-compose.yml healthcheck uses `curl -f http://localhost:8080/health` (Pitfall 6)
- `-trimpath -ldflags="-s -w"` added — matches Makefile and .goreleaser.yml for reproducible smaller binaries
- Two-stage build preserved; EXPOSE 8080 and CMD unchanged; base images (golang:1.25.5-alpine3.23, alpine:3.23) unchanged

### .github/dependabot.yml (Task 4 — INFRA-08)

- `version: 2` Dependabot schema
- Two ecosystems: `gomod` (limit 10) and `github-actions` (limit 5)
- Both: `directory: "/"`, `schedule.interval: weekly`
- Groups per ecosystem: minor+patch bundled, major separate (deliberate human review for majors)
- Commit prefixes: `chore(deps)` for gomod, `chore(ci)` for github-actions, both with `include: scope`
- No assignees/reviewers/labels/docker ecosystem (upstream-friendly)

## Deviations from Plan

None — plan executed exactly as written.

## goreleaser check Status

`goreleaser` is not installed locally in this environment. The `.goreleaser.yml` was validated structurally via Python YAML parsing confirming all required keys, counts, and values. CI's build.yml will perform the definitive validation when the PR is opened.

Expected goreleaser check behavior: should exit 0. Potential non-blocking warning: `LICENSE` file absent at repo root (noted in plan as acceptable for this milestone; DOCS-01 Phase 6 scope).

## docker build Status

Docker daemon not available in this execution environment. Dockerfile structural verification passed all acceptance criteria checks. Plan 03's `build.yml` docker-smoke CI job will definitively validate `docker build .` on the PR.

Expected improvement: significantly smaller image since build stage no longer installs gcc+musl-dev (~50-100MB saved in builder layer; runtime image unchanged).

## GHCR First-Publish Note (Pitfall 2)

The first `v*` tag push after merge may encounter a 403 if the GHCR package has never been published. The package owner must visit:
`https://github.com/<owner>/whatsapp-mcp/pkgs/container/whatsapp-mcp/settings`
and grant the repository "Write" access under "Manage Actions access". This is documented in the `release.yml` file header. Subsequent releases are fully automated.

## Requirements Addressed

- INFRA-06: All three workflows (ci.yml, build.yml, release.yml) use only GITHUB_TOKEN — no fork-specific secrets. SC-3 fully validated after this plan lands.
- INFRA-07: Versioned binaries + GHCR Docker image on v* tags. SC-4 validated on first real tag push.
- INFRA-08: Dependabot opens weekly grouped PRs for gomod and github-actions ecosystems.

## Known Stubs

None.

## Threat Flags

No new security-relevant surface beyond what is documented in the plan's threat model (T-04-01 through T-04-06).

## Self-Check: PASSED

Files confirmed present:
- `.goreleaser.yml`: FOUND
- `.github/workflows/release.yml`: FOUND
- `Dockerfile`: FOUND (modified)
- `.github/dependabot.yml`: FOUND

Commits confirmed:
- f339119: FOUND (goreleaser.yml)
- 5108e49: FOUND (release.yml)
- 5423a2b: FOUND (Dockerfile)
- 245e9af: FOUND (dependabot.yml)
