---
phase: 01-infrastructure-foundations
plan: "01"
subsystem: tooling
tags: [go, golangci-lint, makefile, ci, upstream-pr, lint-baseline]
dependency_graph:
  requires: []
  provides:
    - golangci-lint v2 config (new-from-rev incremental gate)
    - Makefile with all INFRA-02 developer targets
    - upstream-friendly PR discipline documentation
  affects:
    - all subsequent plans (invoke make targets instead of raw go commands)
    - CI workflows (plan 01-03 delegates to make targets)
tech_stack:
  added:
    - golangci-lint v2 (lint runner)
    - GNU Make 3.81 compatible Makefile
  patterns:
    - incremental lint gate via --new-from-rev=origin/main
    - make-delegated CI (CI calls make <target>, not raw go)
    - stub targets with Phase 2 annotations for deferred functionality
key_files:
  created:
    - .golangci.yml
    - Makefile
  modified:
    - CONTRIBUTING.md
    - .gitignore (added whatsapp-mcp binary)
decisions:
  - "Used regex-compatible path patterns in golangci-lint exclusions (not shell globs) — v2 exclusions.paths are regexp, not glob"
  - "CONTRIBUTING.md new section inserted above Project Structure for maximum visibility"
  - "wrapcheck produced 0 findings on full run — no per-package tuning needed at this stage"
  - "make test with no test files exits 0 (go test ./... with zero test files is clean)"
metrics:
  duration_minutes: 5
  completed_date: "2026-04-21"
  tasks_completed: 3
  files_changed: 4
---

# Phase 01 Plan 01: Lint Foundation Summary

Established the repo's lint baseline and developer-command surface as Bundle #1 of the D-04 five-bundle sequence: `.golangci.yml` (golangci-lint v2 with D-07 linter set, D-08 incremental gate, D-09 exclusions), `Makefile` (all 12 INFRA-02 targets), and `CONTRIBUTING.md` upstream-friendly PR discipline section.

## What Was Built

### Task 1: `.golangci.yml` v2 config

Created `.golangci.yml` with:
- `version: "2"` and `linters.default: standard` (v2 schema)
- 11 D-07 linters enabled: errcheck, errorlint, bodyclose, gosec, revive, misspell, copyloopvar, fatcontext, noctx, exhaustive, wrapcheck
- `issues.new-from-rev: origin/main` incremental gate (D-08)
- `linters.exclusions.generated: strict` for generated-code header detection
- Path exclusions for `storage/sqlc/` (Phase 2 sqlc output) and mock patterns
- `wrapcheck.ignore-sig-regexps` pre-seeded with `\.ErrNoRows$` and `^io\.EOF$` (Pitfall 3)
- `exhaustive.default-signifies-exhaustive: true` for switch exhaustiveness

**Commits:** 21890c6, 7487b5d

### Task 2: `Makefile` with all INFRA-02 targets

Created `Makefile` with 12 targets under `.PHONY`:
- `build`: `go build -trimpath -ldflags="-s -w" -o whatsapp-mcp .`
- `test`: `go test -race -count=1 ./...` (TEST-04 compliance)
- `lint`: `golangci-lint run --new-from-rev=origin/main` (D-08)
- `lint-full`: `golangci-lint run` (full suite, no flags)
- `run`, `fmt`, `vet`, `tidy`, `migrate`: standard go commands
- `schema`, `generate`: Phase 2 stubs with annotation echoes
- `help`: descriptive target listing

All recipe lines use tab indentation. GNU Make 3.81 compatible.

**Commit:** 4b70ada

### Task 3: CONTRIBUTING.md upstream-friendly section (INFRA-10)

Added "Upstream-Friendly Contributions" H2 section immediately after the intro paragraph and before "Project Structure". Contains:
- One-concern-per-PR rule with concrete examples
- No fork-specific secrets/branding (GITHUB_TOKEN only)
- Neutral-toned commit messages policy
- No style-only diffs rule
- Prefer extending existing patterns
- Phase 1 five-bundle landing order reference
- Cross-reference to `CLAUDE.md` §Upstream-friendly changes

File grew from 207 to 240 lines (additive only; all existing sections preserved).

**Commit:** b9f2f6c

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Fixed .golangci.yml path exclusion patterns for golangci-lint v2**

- **Found during:** Phase-level verification after Task 3
- **Issue:** The plan's RESEARCH.md YAML used shell-glob patterns (`storage/sqlc/**`, `**/mock_*.go`, `**/*_mock.go`) in `exclusions.paths`. golangci-lint v2 treats these as regexp, not globs, causing parse error: `invalid nested repetition operator: **`
- **Fix:** Replaced with regex-compatible patterns: `storage/sqlc/`, `mock_.*\.go`, `.*_mock\.go`
- **Files modified:** `.golangci.yml`
- **Commit:** 7487b5d

## Linter Analysis

**wrapcheck findings on first full run:** 0 findings. No per-package exclusion tuning needed at this stage. D-07's tuning knob (allow per-package exclusion if >20 findings remain) is not triggered.

**All linters in the enabled set:**
1. errcheck
2. errorlint
3. bodyclose
4. gosec
5. revive
6. misspell
7. copyloopvar
8. fatcontext
9. noctx
10. exhaustive
11. wrapcheck

Plus `standard` preset linters (staticcheck, govet, ineffassign, unused, etc.)

## CONTRIBUTING.md Insertion Point

New section inserted **above `## Project Structure`** (immediately after intro paragraph), as specified by the plan. This is the highest-visibility position for the most load-bearing rule.

## Open Question for Plan 02

`make test` with zero test files exits 0 (`go test ./...` with no `*_test.go` files is clean). The first test lands in Plan 02 — this is expected and OK.

## Known Stubs

| Stub | File | Reason |
|------|------|--------|
| `make schema` | Makefile | Phase 2 (STORAGE-03) will implement real sqlc schema derivation |
| `make generate` | Makefile | Phase 2 (STORAGE-02) will implement real sqlc generate |

These stubs exit 0 with an explanatory message — they do not block any current plan goal.

## Threat Flags

None. This plan only adds tooling config and documentation — no network endpoints, auth paths, file access patterns, or schema changes at trust boundaries.

## Self-Check: PASSED

- `.golangci.yml` exists: FOUND
- `Makefile` exists: FOUND
- `CONTRIBUTING.md` updated: FOUND (240 lines, 10 H2 sections)
- Commits: 21890c6, 4b70ada, b9f2f6c, 7487b5d — all present in git log
- `golangci-lint config verify` exits 0: VERIFIED
- `golangci-lint run --new-from-rev=origin/main` exits 0: VERIFIED (0 issues)
- `make help && make schema && make generate && make tidy && make fmt && make vet && make build` exits 0: VERIFIED
