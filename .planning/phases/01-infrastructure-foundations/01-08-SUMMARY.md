---
phase: 01-infrastructure-foundations
plan: "08"
subsystem: infra
tags: [go, lint, golangci-lint, revive, testing, upstream-pr]

requires:
  - phase: 01-infrastructure-foundations
    provides: golangci-lint v2 baseline config from plan 01-01

provides:
  - revive context-as-argument rule configured with allowTypesBefore for *testing.T,testing.TB
  - zero new-code lint findings on storage/messaging test helpers

affects:
  - any future test helpers that follow the (t *testing.T, ctx context.Context, ...) convention

tech-stack:
  added: []
  patterns:
    - "revive allowTypesBefore encodes t-first test-helper convention without weakening the gate"

key-files:
  created: []
  modified:
    - .golangci.yml

key-decisions:
  - "Configure revive allowTypesBefore rather than reorder helpers to (ctx, t, ...) — preserves Go test idiom and upstream-PR shape"
  - "Narrow allowance: only *testing.T and testing.TB — not a blanket suppression of context-as-argument"

patterns-established:
  - "Test helpers take (t *testing.T, ctx context.Context, ...) as declared in revive config — no future helper needs to deviate"

requirements-completed: [INFRA-01]

duration: 3min
completed: 2026-04-22
---

# Phase 01 Plan 08: Test Helper ctx Ordering Summary

**revive `context-as-argument` rule configured with `allowTypesBefore: "*testing.T,testing.TB"` — clears 3 findings in messaging test helpers without touching any Go source**

## Performance

- **Duration:** ~3 min
- **Started:** 2026-04-22T09:05:00Z
- **Completed:** 2026-04-22T09:06:30Z
- **Tasks:** 2 (1 config change + 1 verification)
- **Files modified:** 1 (.golangci.yml)

## Accomplishments

- Added `linters.settings.revive.rules[context-as-argument]` with `allowTypesBefore: "*testing.T,testing.TB"` to `.golangci.yml`
- Cleared all 3 `revive` `context-as-argument` findings in `storage/messaging/dynamic_test.go` (line 16) and `storage/messaging/repository_test.go` (lines 25, 35)
- Confirmed zero new revive findings introduced by the config addition
- All helper signatures (`seedForDynamic`, `seedChat`, `seedMessage`) and every call site unchanged
- `go test -race -count=1 ./storage/messaging/...` passes; `go build ./...` clean

## Task Commits

1. **Task 1: Configure revive context-as-argument rule** - `74411b8` (chore)
2. **Task 2: Verify signatures and tests** - (verification only, no new files — no separate commit)

**Plan metadata:** (see final docs commit)

## Files Created/Modified

- `.golangci.yml` - Added `revive.rules` block under `linters.settings` with `context-as-argument` + `allowTypesBefore: "*testing.T,testing.TB"`

## Decisions Made

- **allowTypesBefore over signature reorder:** The plan explicitly rejected moving `ctx` to position 1. That would violate Go's universal test-helper convention (`t *testing.T` first) and create fork-specific deviation from upstream. The `allowTypesBefore` argument in revive's own docs endorses this approach for test helpers.
- **Narrow scope:** Only `*testing.T` and `testing.TB` added to the allowlist — the rule continues to enforce `ctx`-first for all non-test signatures.

## Deviations from Plan

None — plan executed exactly as written. Single `.golangci.yml` diff, no Go source modified.

## Issues Encountered

- `golangci-lint config verify --config .golangci.yml` failed with a network timeout (schema fetch from golangci-lint.run). Verified config validity via `python3 -c "import yaml; yaml.safe_load(open('.golangci.yml'))"` (YAML valid) and confirmed zero findings by running the linter directly. This is an environmental network issue unrelated to the config change.

## User Setup Required

None — no external service configuration required.

## Next Phase Readiness

- `.golangci.yml` revive config is complete for test-helper convention; future packages can follow `(t *testing.T, ctx context.Context, ...)` without lint friction
- No blockers for subsequent plans

---
*Phase: 01-infrastructure-foundations*
*Completed: 2026-04-22*
