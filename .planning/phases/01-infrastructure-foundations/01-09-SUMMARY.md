---
phase: 01-infrastructure-foundations
plan: "09"
subsystem: storage/storetest, storage/webhooks, whatsapp
tags: [go, lint, noctx, revive, upstream-pr]
dependency_graph:
  requires: []
  provides: [clean-lint-baseline]
  affects: [storage/storetest, storage/webhooks, whatsapp]
tech_stack:
  added: []
  patterns: [t.Context() for test lifecycle-aware contexts]
key_files:
  created: []
  modified:
    - storage/storetest/newtestdb.go
    - storage/webhooks/repository.go
    - whatsapp/handlers_test.go
decisions:
  - "Used t.Context() (Go 1.24+) rather than context.Background() — project is on Go 1.25.5 so this is safe and provides test-timeout-aware cancellation"
  - "context import not added to newtestdb.go — t.Context() is on *testing.T, no import needed"
  - "No other file in storage/webhooks/ had a prior package comment, so repository.go is the correct and sole target"
  - "meta parameter in handlers_test.go closure confirmed unused by grep — only occurrence is the declaration line"
metrics:
  duration: "< 5 minutes"
  completed: "2026-04-22"
  tasks_completed: 3
  tasks_total: 3
  files_changed: 3
---

# Phase 01 Plan 09: Storage Small Lint Fixes Summary

Resolved 3 small new-code lint findings (noctx, package-comments, unused-parameter) across three files. Each fix is a one-line or one-word change with no behavior change.

## Tasks Completed

| Task | Name | Commit | Files |
|------|------|--------|-------|
| 1 | noctx: db.Ping() → db.PingContext(t.Context()) | 8f82dfc | storage/storetest/newtestdb.go |
| 2 | revive package-comments: add webhooks doc comment | 554ce37 | storage/webhooks/repository.go |
| 3 | revive unused-parameter: rename meta to _ | a440666 | whatsapp/handlers_test.go |

## Changes Made

### Task 1 — storage/storetest/newtestdb.go (noctx)

- Replaced `db.Ping()` with `db.PingContext(t.Context())`.
- `t.Context()` is available since Go 1.24; project is on Go 1.25.5 — safe to use.
- No `context` import needed: `t.Context()` is a method on `*testing.T`, not a standalone package call.
- Function signature `NewTestDB(t *testing.T) *sql.DB` is unchanged.
- Test context cancels automatically on test cleanup or timeout, satisfying the T-01-09-01 threat mitigation.

### Task 2 — storage/webhooks/repository.go (revive package-comments)

- Added a 3-line `// Package webhooks ...` doc comment immediately above the `package webhooks` line.
- No other file in `storage/webhooks/` had a prior package comment (confirmed via grep).
- Comment mirrors the shape of `storage/messaging/repository.go` for consistency.

### Task 3 — whatsapp/handlers_test.go (revive unused-parameter)

- Renamed `meta *messaging.MediaMetadata` to `_ *messaging.MediaMetadata` in the `fakeDownload` closure.
- Confirmed: `meta` appears only in the declaration line — not referenced in the closure body.
- `ctx` parameter IS used (`ctx.Done()` is selected on) — left unchanged.
- Closure signature is preserved; no callers affected.

## Verification Results

- `golangci-lint run --new-from-rev=origin/main` per-file: zero noctx, zero package-comments, zero unused-parameter findings.
- Note: running golangci-lint on `whatsapp/handlers_test.go` in single-file mode reports a pre-existing `undefined: downloadWithPool` typecheck error (golangci-lint cannot resolve the sibling `handlers.go` in single-file mode). This is pre-existing and unrelated to this plan's changes — full package `go test -race -count=1 ./whatsapp/...` passes cleanly.
- `go test -race -count=1 ./...` exits 0.
- `go build ./...` exits 0.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Removed unnecessary `context` import after adding it**

- **Found during:** Task 1 verification
- **Issue:** Plan instructed adding `"context"` to imports, but `t.Context()` is on `*testing.T` — no import needed. Adding it caused `"context" imported and not used` compile error.
- **Fix:** Reverted the `context` import addition; used `db.PingContext(t.Context())` without any new import.
- **Files modified:** storage/storetest/newtestdb.go
- **Commit:** 8f82dfc (the final committed state is correct)

## Known Stubs

None.

## Threat Flags

None.

## Self-Check

- [x] storage/storetest/newtestdb.go — contains `db.PingContext(t.Context())`, no `db.Ping()`
- [x] storage/webhooks/repository.go — starts with `// Package webhooks`
- [x] whatsapp/handlers_test.go — closure has `_ *messaging.MediaMetadata`
- [x] Commits 8f82dfc, 554ce37, a440666 all exist in git log
- [x] `go test -race -count=1 ./...` exits 0

## Self-Check: PASSED
