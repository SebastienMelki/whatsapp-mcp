---
phase: 04-webhook-taxonomy-cross-cutting-quality
plan: 07
subsystem: observability
tags: [logging, slog, correlation-id, context, quality-01, quality-04]
dependency_graph:
  requires: [04-06]
  provides:
    - "whatsapp.InitLogging(cfg.LogConfig) — process-wide slog installer"
    - "whatsapp.WithCorrelationID / CorrelationIDFromContext / FromContext ctx helpers"
    - "whatsapp.NewCorrelationID() (UUID v7, time-sortable)"
    - "whatsapp.NewSlogLogger() — adapter satisfying whatsapp.Logger via slog.Default()"
    - "webhook.deliveryTask.correlationID — Pitfall 6 carrier"
  affects: [webhook/, whatsapp/, main.go]
tech_stack:
  added: ["log/slog (stdlib) usage"]
  patterns: ["ctx-threaded correlation id", "bespoke ctxKey{} struct", "slog.SetDefault before go-spawn"]
key_files:
  created:
    - whatsapp/logctx.go
    - whatsapp/logctx_test.go
    - whatsapp/logger_slog_test.go
    - webhook/delivery_correlation_test.go
  modified:
    - whatsapp/logger.go
    - whatsapp/handlers_message.go
    - whatsapp/handlers_history.go
    - whatsapp/handlers_contact.go
    - whatsapp/handlers_group.go
    - webhook/webhook.go
    - webhook/delivery.go
    - webhook/handler.go
    - main.go
decisions:
  - "UUID v7 chosen over ULID for correlation IDs — zero new deps, same 128-bit time-sortable property (see Deviation from D-5 in plan header)"
  - "Pitfall 5 guard: whatsapp.InitLogging(cfg.Log) lives immediately after config.Load() in main.go, before NewWebhookManager/Start and any go-spawn"
  - "Pitfall 6 guard: deliveryTask stashes correlationID at dispatch; worker reconstructs ctx via whatsapp.WithCorrelationID(m.ctx, task.correlationID) before calling deliverWebhook"
  - "2a/2b/2c split keeps each commit upstream-reviewable with a single concern (wiring / worker propagation / handler ingress)"
  - "deliverWebhook + recordFailure gain ctx parameter; existing D-16 Stop-cancels-in-flight behaviour preserved because the ctx is a child of m.ctx"
metrics:
  duration: "~25 minutes"
  completed: 2026-04-22
  tasks: 4
  files: 13
---

# Phase 04 Plan 07: slog + correlation-ID Summary

Install stdlib `log/slog` as the process logger and thread a UUID v7 (time-sortable per D-5 deviation note) correlation ID through every event ingress so every webhook delivery log line carries the same `correlation_id`. Existing `whatsapp.Logger` interface preserved via slog-backed adapter.

## One-liner

Structured slog wiring with ctx-threaded UUID-v7 correlation IDs, including a worker-pool Pitfall-6 guard that stashes the id on `deliveryTask` so it survives the goroutine hand-off.

## Changes

### Task 1 — whatsapp/logctx.go + slog adapter

New `whatsapp/logctx.go` exports `InitLogging`, `WithCorrelationID`, `CorrelationIDFromContext`, `FromContext`, and `NewCorrelationID`. The ctx key is a private `struct{ name string }` to prevent collisions. `newCorrelationID()` returns `uuid.NewV7().String()` (with v4 fallback for the vanishingly-rare error path).

New slog adapter in `whatsapp/logger.go` (`slogAdapter` / `NewSlogLogger`) satisfies the existing `Logger` interface by forwarding Printf-style calls to `slog.Default()` at matching levels. No caller migration required.

Tests cover round-trip, empty ctx, format/level parsing (including JSON and warn-level gating), adapter-to-default routing, and the v7 time-sortable property via a 5-id generation-with-sleep sequence whose lexicographic sort equals generation order.

Commit: `5b9b1b5 feat(04-07): add slog context helpers + Logger adapter`

### Task 2a — main.go slog installation (Pitfall 5)

`whatsapp.InitLogging(cfg.Log)` is now called immediately after `config.Load()` and before any goroutine-spawning constructor (`webhookManager.Start()`, the whatsmeow adapter, the HTTP server). `slog.SetDefault` is not safe to race against concurrent `slog.Default()` readers, so ordering here is load-bearing.

Commit: `8a4a4bc feat(04-07): wire slog default in main.go before any goroutine spawn`

### Task 2b — webhook/ correlation propagation (Pitfall 6)

- `deliveryTask` gains a `correlationID string` field. `dispatch()` reads the id from `ctx` (via `whatsapp.CorrelationIDFromContext`) and stashes it on every enqueued task.
- `worker()` reconstructs a child ctx via `whatsapp.WithCorrelationID(m.ctx, task.correlationID)` before calling `deliverWebhook`. The reconstructed ctx is still a child of `m.ctx`, so `Stop()`'s cancellation still propagates (D-16 preserved).
- `deliverWebhook` + `recordFailure` take a `ctx context.Context` parameter and log via `whatsapp.FromContext(ctx).{Info,Warn,Error}` with structured `slog.String/Int` attributes. All prior `m.log.Printf` call sites inside these functions are migrated.
- Every `webhook.Handler` HTTP endpoint (Create/List/Get/Update/Delete/Test/Stats) mints a fresh correlation id at `r.Context()` ingress.
- New `TestDelivery_LogsCorrelationID` end-to-end asserts that the dispatched id survives the worker hand-off and appears as `correlation_id=<id>` on delivery log lines.
- TODO markers left on the `url` attribute inside `deliverWebhook` — plan 04-08 wraps with `redactURL`.

Commit: `9eec535 feat(04-07): propagate correlation_id across webhook worker boundary`

### Task 2c — handlers_*.go correlation ingress

Each of `handleMessage`, `handleHistorySync`, `handleContact`, `handlePushName`, and `handleGroupInfo` now wraps `c.ctx` with a fresh correlation id as the first statement, so the outgoing webhook dispatch inherits the id. `handlers_contact.go` migrates its `Debugf` lines to structured slog calls (those were the shortest functions and had no other dependencies); the other handlers keep their existing `c.log.*` calls — the adapter's fileLogger-to-slog bridge is out of scope for this plan.

Commit: `cbebd71 feat(04-07): mint correlation id at whatsapp handler entry points`

## Deviations from Plan

### Auto-fixed issues

None. The plan executed exactly as written. The Task-1-level "Deviation from D-5" (UUID v7 vs ULID) is documented inline in both `logctx.go` and the plan header — it is a discretionary choice under the D-5 spirit (time-sortable 128-bit correlation IDs) explicitly permitted by the plan's deviation note.

### Authentication gates

None.

## Pitfall Compliance

| Pitfall | Guard | Verification |
|---------|-------|--------------|
| Pitfall 5 (slog.SetDefault race) | `whatsapp.InitLogging(cfg.Log)` in main.go precedes every `go`-spawn (webhookManager.Start, httpServer goroutine, whatsmeow adapter goroutines). | `grep -nE "whatsapp.InitLogging\|webhookManager.Start\|go func" main.go` shows line-70 InitLogging before line-139 Start and line-277 go-func. |
| Pitfall 6 (correlation lost across goroutine boundary) | `deliveryTask.correlationID` captured at dispatch; `worker()` reconstructs ctx via `whatsapp.WithCorrelationID(m.ctx, task.correlationID)` before `deliverWebhook`. | `TestDelivery_LogsCorrelationID` in `webhook/delivery_correlation_test.go` asserts `correlation_id=<ingress-id>` appears on delivery log lines. |

## Threat Model Update

All STRIDE entries from the plan resolved as planned:

- **T-04-07-01** (slog.SetDefault race): mitigated via main.go ordering (2a).
- **T-04-07-02** (URL logging incl. secrets): accepted for now; TODO markers flag the redactURL sweep in plan 04-08.
- **T-04-07-03** (lost correlation across goroutine boundary): mitigated via deliveryTask.correlationID + worker reconstruction (2b); test-verified.
- **T-04-07-04** (predictable correlation id): accepted; UUID v7 gives 74 bits of entropy after the 48-bit timestamp, matching ULID's unpredictability class.

No new HIGH-severity threats introduced. No new threat flags.

## Verification

- `go build ./...` — clean
- `go test -race ./...` — all packages green, no data races
- `go vet ./...` — clean
- `grep "go.mau.fi/whatsmeow" whatsapp/logctx.go whatsapp/logger.go` — zero hits (CLAUDE.md §WhatsApp library isolation preserved)
- Ordering: `whatsapp.InitLogging` at main.go:70 precedes `webhookManager.Start()` at main.go:139 and the HTTP server `go func()` at main.go:277.

## Known Stubs

None. Every exported symbol has a real implementation and test coverage.

## Self-Check: PASSED

Verified (all absolute paths under `/Users/sebastienmelki/Documents/documents_sebastiens_mac_mini/Workspace/whatsapp-mcp/.claude/worktrees/agent-ac3bd0a3/`):

- FOUND: `whatsapp/logctx.go`
- FOUND: `whatsapp/logctx_test.go`
- FOUND: `whatsapp/logger_slog_test.go`
- FOUND: `whatsapp/logger.go` (modified — `NewSlogLogger`, `slogAdapter`)
- FOUND: `webhook/delivery_correlation_test.go`
- FOUND: `webhook/webhook.go` (modified — `deliveryTask.correlationID`, worker ctx reconstruction)
- FOUND: `webhook/delivery.go` (modified — ctx param, slog call sites)
- FOUND: `webhook/handler.go` (modified — correlation id minted per HTTP handler)
- FOUND: `main.go` (modified — `InitLogging` before go-spawn)
- FOUND: commit `5b9b1b5`
- FOUND: commit `8a4a4bc`
- FOUND: commit `9eec535`
- FOUND: commit `cbebd71`
