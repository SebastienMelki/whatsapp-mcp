---
phase: 01-infrastructure-foundations
plan: "06"
subsystem: whatsapp
tags: [go, whatsapp, history-sync, worker-pool, semaphore, concurrency, bug-fix, test-first, media-download]
dependency_graph:
  requires: [01-04]
  provides: [bounded-history-sync-download-pool, WHATSAPP_HISTORY_DOWNLOAD_WORKERS-env]
  affects: [whatsapp/config.go, whatsapp/handlers.go, whatsapp/handlers_test.go]
tech_stack:
  added: []
  patterns: [chan struct{} semaphore, pure package-level helper, TDD test-first RED/GREEN, atomic CAS high-water mark]
key_files:
  created:
    - whatsapp/handlers_test.go
  modified:
    - whatsapp/config.go
    - whatsapp/handlers.go
decisions:
  - downloadWithPool extracted as package-level pure helper (no receiver, no waLog.Logger) to preserve CLAUDE.md WhatsApp library isolation — tests never touch whatsmeow
  - Completion-logger goroutine at L784-788 deleted per D-18a: new pool's wg.Wait() makes it redundant and it races with the extracted wg
  - workers < 1 guard clamps to 1 to prevent make(chan struct{}, 0) panic on misconfiguration
  - B-10 commit split: Task 3a (unbounded helper) before Task 2 (failing test) before Task 3b (semaphore bound) keeps git bisect workable
metrics:
  duration: ~8 minutes
  completed_date: "2026-04-22"
  tasks_completed: 4
  files_changed: 3
requirements_addressed: [TEST-05]
---

# Phase 01 Plan 06: History Sync Pool Fix Summary

**One-liner:** Bounded goroutine pool for history-sync media downloads via `chan struct{}` semaphore (default 5 workers, env-overridable) with test-first regression under `-race`.

## What Was Built

The history-sync handler at `whatsapp/handlers.go:741-789` previously spawned one unbounded goroutine per pending download — thousands of parallel HTTP requests on a large first-sync could exhaust process resources and trigger WhatsApp anti-spam detection. This plan closes that bug (TEST-05 / D-17) with four commits in B-10-mandated order.

## Commit Sequence (B-10 enforced)

| # | Hash | Type | Description |
|---|------|------|-------------|
| 1 | `a21450d` | `feat` | Add `WHATSAPP_HISTORY_DOWNLOAD_WORKERS` config field to `MediaConfig` |
| 2 | `a5afbf9` | `refactor` | Extract `downloadWithPool` pure helper (unbounded; completion-logger goroutine deleted per D-18a) |
| 3 | `77868d9` | `test` | Add failing regression `TestHistoryDownloadPool_RespectsPoolSize` (RED state: 100 concurrent > 5) |
| 4 | `d4e5370` | `fix` | Add `workers`-sized semaphore — test flips RED → GREEN |

The four commits form a clean `git bisect` path: commit 1 and 2 are green (no behavior change), commit 3 introduces the failing test, commit 4 makes it pass.

## Key Artifacts

### `whatsapp/config.go`
- Added `HistoryDownloadWorkers int` field to `MediaConfig` struct with inline comment referencing D-17
- Wired `config.GetEnvInt("WHATSAPP_HISTORY_DOWNLOAD_WORKERS", 5)` in `LoadMediaConfig`
- Diff: exactly +2 lines, zero deleted lines

### `whatsapp/handlers.go`
- New `downloadWithPool` package-level function (no receiver) with exact signature:
  ```go
  func downloadWithPool(
      ctx context.Context,
      items []*storage.MediaMetadata,
      workers int,
      download func(context.Context, *storage.MediaMetadata) error,
  ) (succeeded, failed int)
  ```
- `downloadWithPool` body: zero references to `waLog`, `c.log`, or any whatsmeow type — verified with grep
- Inline loop at L741-789 replaced with `downloader` closure + `items []*storage.MediaMetadata` + `downloadWithPool(c.ctx, items, c.mediaConfig.HistoryDownloadWorkers, downloader)` + inline `c.log.Infof` completion log
- Trailing completion-logger goroutine (`go func() { wg.Wait(); c.log.Infof(...) }()`) deleted per D-18a
- All business logic preserved: `messageByID` lookup, ctx-cancel check, 60s `WithTimeout`, 404/410 error classification, `UpdateDownloadStatus` calls, success `Infof`
- Net diff: +143 lines, -41 lines (helper additions offset loop-body extraction + trailing goroutine deletion)

### `whatsapp/handlers_test.go` (new file)
- `package whatsapp` (internal test — accesses unexported `downloadWithPool`)
- `TestHistoryDownloadPool_RespectsPoolSize`: N=100 synthetic downloads, workers=5, 50ms sleep per item
- High-water mark tracked via `atomic.Int32` + CAS loop — race detector observes shared-memory semantics
- Asserts: `maxActive.Load() <= int32(workers)`, `callCount == numDownloads`, `succeeded == N`, `failed == 0`
- Zero whatsmeow references, zero `stubClientLogger`, zero `itoaN` helper

## CLAUDE.md WhatsApp Library Isolation

`grep go.mau.fi/whatsmeow whatsapp/handlers_test.go` → zero hits confirmed.

The `downloadWithPool` helper takes no logger parameter; all `c.log.*` calls (typed `waLog.Logger`, a whatsmeow interface) stay inside the `downloader` closure at the call site in `handleHistorySync` where the real logger already lives. This is the architectural move that makes the test possible without violating isolation.

## TDD Gate Compliance

RED gate commit: `77868d9` (`test(whatsapp): add regression for history-sync pool bound`)
GREEN gate commit: `d4e5370` (`fix(whatsapp): bound history-sync downloadWithPool via semaphore (D-17)`)

Both gates confirmed in git log. Test failure at RED state was assertion failure (`100 is not less than or equal to 5`), not compile error — helper existed, was just unbounded.

## Threat Model Coverage

| Threat | Mitigation |
|--------|-----------|
| T-06-01: Unbounded goroutines exhaust resources / trigger anti-spam | Semaphore caps at `workers` (default 5); regression test asserts bound under `-race` every CI run |
| T-06-02: `WHATSAPP_HISTORY_DOWNLOAD_WORKERS=0` or negative | `workers < 1` guard clamps to 1; non-integer values fall back to default 5 via `config.GetEnvInt` |
| T-06-05: Trailing completion goroutine leak (one per sync) | Deleted per D-18a; replaced with synchronous inline `c.log.Infof` after `wg.Wait()` |

## D-18a Scope Note (for PR body)

The trailing completion-logger goroutine deletion is explicitly within D-17's minimum-diff surface:
1. The new pool's `wg.Wait()` in `downloadWithPool` makes the separate goroutine redundant
2. The separate goroutine races with the extracted `wg` in any correct fix attempt
3. This is NOT scope creep — it is the minimum change required for correctness

What is deferred (Phase 4 QUALITY-04): unbounded goroutine spawn at `handleMessage` auto-download (~L423) and webhook backoff goroutines. These are separate concerns not fixed by this plan; their locations are documented for the Phase 4 audit.

## Deviations from Plan

None — plan executed exactly as written. Commit order matched B-10: Task 1 → Task 3a → Task 2 → Task 3b.

## Known Stubs

None. All wiring is complete end-to-end: env var → `MediaConfig.HistoryDownloadWorkers` → semaphore capacity in `downloadWithPool`.

## Open Follow-Up (SaaS backlog)

`docker-compose.yml` example value for `WHATSAPP_HISTORY_DOWNLOAD_WORKERS` — not added in this plan (default 5 is safe; env var is optional). Worth adding if users report confusion about tuning concurrency.

## Self-Check: PASSED

| Item | Status |
|------|--------|
| whatsapp/config.go | FOUND |
| whatsapp/handlers.go | FOUND |
| whatsapp/handlers_test.go | FOUND |
| .planning/phases/01-infrastructure-foundations/01-06-SUMMARY.md | FOUND |
| commit a21450d (feat: config field) | FOUND |
| commit a5afbf9 (refactor: unbounded helper) | FOUND |
| commit 77868d9 (test: failing regression) | FOUND |
| commit d4e5370 (fix: semaphore bound) | FOUND |
