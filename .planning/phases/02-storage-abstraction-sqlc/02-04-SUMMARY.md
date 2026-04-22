---
phase: 02-storage-abstraction-sqlc
plan: "04"
subsystem: webhook
tags: [storage, migration, webhook, consumer]
dependency_graph:
  requires:
    - storage/webhooks/repository.go (Plan 02)
    - storage/messaging/repository.go (Plan 01)
  provides:
    - webhook/ package consuming webhooks.Repository
    - webhook/ package consuming messaging.MessageWithNames
  affects:
    - main.go (plan 03 wires whRepo to NewWebhookManager + NewHandler)
tech_stack:
  added: []
  patterns:
    - ctx threading from r.Context() in HTTP handlers
    - m.ctx (manager lifecycle context) for background repo calls in worker/delivery
decisions:
  - "Kept helper name newInMemoryWebhookStore (minimum diff); return type changed to webhooks.Repository"
  - "ctx field already existed on WebhookManager struct (no change needed — pre-existing from D-16 fix)"
  - "recordFailure takes explicit ctx parameter (plumbed from m.ctx at all call sites in deliverWebhook)"
  - "UpdateWebhook in handler.go sets wh.UpdatedAt = time.Now() before calling repo.UpdateWebhook (was relying on legacy store internals)"
key_files:
  created: []
  modified:
    - webhook/webhook.go
    - webhook/handler.go
    - webhook/delivery.go
    - webhook/webhook_test.go
metrics:
  duration: "4 minutes"
  completed_date: "2026-04-22"
  tasks_completed: 2
  files_created: 0
  files_modified: 4
---

# Phase 02 Plan 04: Webhook Consumer Migration Summary

Migrated the `webhook/` package off legacy `storage.WebhookStore` / `storage.WebhookRegistration` / `storage.DeliveryAttempt` / `storage.MessageWithNames` onto `webhooks.Repository` + `webhooks.Registration` / `webhooks.DeliveryAttempt` and `messaging.MessageWithNames`. All 4 files updated; `go test -race -count=1 ./webhook/...` passes.

## What Was Built

### Task 1: Core files migrated (webhook.go, handler.go, delivery.go)

**webhook/webhook.go** — 6 call sites updated:
- `store *storage.WebhookStore` → `repo webhooks.Repository` (struct field)
- `NewWebhookManager(store *storage.WebhookStore, ...)` → `NewWebhookManager(repo webhooks.Repository, ...)`
- `m.store.ListWebhooks(true)` → `m.repo.ListWebhooks(m.ctx, true)` (EmitMessageEvent)
- `storage.MessageWithNames` → `messaging.MessageWithNames` (EmitMessageEvent + buildMessagePayload params)
- `deliveryTask.webhook` field: `storage.WebhookRegistration` → `webhooks.Registration`
- `TestDelivery(webhook storage.WebhookRegistration, ...)` → `TestDelivery(webhook webhooks.Registration, ...)`
- Imports: `whatsapp-mcp/storage` removed; `whatsapp-mcp/storage/webhooks` + `whatsapp-mcp/storage/messaging` added

**webhook/handler.go** — 12 call sites updated:
- `store *storage.WebhookStore` → `repo webhooks.Repository` (struct field)
- `NewHandler(manager, store *storage.WebhookStore, ...)` → `NewHandler(manager, repo webhooks.Repository, ...)`
- All 6 HTTP handlers derive `ctx := r.Context()` and thread it through every repo call
- `storage.WebhookRegistration{...}` → `webhooks.Registration{...}` (CreateWebhook handler)
- `h.store.CreateWebhook(webhook)` → `h.repo.CreateWebhook(ctx, reg)`
- `h.store.ListWebhooks(false)` → `h.repo.ListWebhooks(ctx, false)`
- `h.store.GetWebhook(id)` → `h.repo.GetWebhook(ctx, id)` (GetWebhook, UpdateWebhook, TestWebhook, GetWebhookStats)
- `h.store.UpdateWebhook(*webhook)` → `h.repo.UpdateWebhook(ctx, *wh)` (with explicit `wh.UpdatedAt = time.Now()`)
- `h.store.DeleteWebhook(id)` → `h.repo.DeleteWebhook(ctx, id)`
- `h.store.GetDeliveryStats(id, since)` → `h.repo.GetDeliveryStats(ctx, id, since)`
- Import: `whatsapp-mcp/storage` removed; `whatsapp-mcp/storage/webhooks` added

**webhook/delivery.go** — 4 call sites updated:
- `deliverWebhook(webhook storage.WebhookRegistration, ...)` → `deliverWebhook(webhook webhooks.Registration, ...)`
- `recordFailure(webhook storage.WebhookRegistration, ...)` → `recordFailure(ctx context.Context, webhook webhooks.Registration, ...)`
- `storage.DeliveryAttempt{...}` → `webhooks.DeliveryAttempt{...}` (success + failure paths)
- `m.store.RecordDelivery(attempt)` → `m.repo.RecordDelivery(m.ctx, attempt)` / `m.repo.RecordDelivery(ctx, attempt)`
- Import: `whatsapp-mcp/storage` removed; `whatsapp-mcp/storage/webhooks` added; `"context"` added

### Task 2: Test file migrated (webhook_test.go)

- `newInMemoryWebhookStore` return type: `*storage.WebhookStore` → `webhooks.Repository` (name kept for minimum diff)
- Helper body: `storage.NewWebhookStore(db)` → `webhooks.NewRepository(db)`
- `storage.WebhookRegistration{...}` → `webhooks.Registration{...}` (2 instances with CreatedAt/UpdatedAt added)
- `storage.MessageWithNames{...}` → `messaging.MessageWithNames{...}` (2 instances)
- `storage.Message{...}` → `messaging.Message{...}` (embedded field in MessageWithNames, 2 instances)
- All repo calls updated with `ctx := context.Background()` per test function
- `storage.NewMigrator` retained (migration infrastructure unchanged per STORAGE-07)
- Imports: `whatsapp-mcp/storage/webhooks` + `whatsapp-mcp/storage/messaging` + `"context"` added

### ctx field status

`ctx context.Context` and `cancel context.CancelFunc` fields already existed on `WebhookManager` from the D-16 race fix. No changes required.

### Helper name decision

Kept `newInMemoryWebhookStore` (Option B — minimum diff). Return type changed to `webhooks.Repository`; body now returns `webhooks.NewRepository(db)`.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing] Set wh.UpdatedAt before calling repo.UpdateWebhook in handler.go**
- **Found during:** Task 1, UpdateWebhook handler
- **Issue:** Legacy `store.UpdateWebhook(*webhook)` internally set `updated_at` to the current time. `webhooks.Repository.UpdateWebhook` uses the `UpdatedAt` field from the passed `Registration` verbatim (no internal timestamp injection). Without setting `wh.UpdatedAt = time.Now()`, the timestamp in the DB would remain stale.
- **Fix:** Added `wh.UpdatedAt = time.Now()` before `h.repo.UpdateWebhook(ctx, *wh)` in the UpdateWebhook handler.
- **Files modified:** `webhook/handler.go`
- **Commit:** e42a742 (included in Task 1 commit 3d8cc51)

**2. [Rule 2 - Missing] Added CreatedAt/UpdatedAt to Registration literals in test**
- **Found during:** Task 2
- **Issue:** `webhooks.Registration` requires `CreatedAt` and `UpdatedAt` fields (unlike the legacy `storage.WebhookRegistration` which had the store set them). Test literals needed those fields populated for the repo's JSON/timestamp write to succeed.
- **Fix:** Added `CreatedAt: time.Now(), UpdatedAt: time.Now()` to both test `webhooks.Registration{}` literals.
- **Files modified:** `webhook/webhook_test.go`
- **Commit:** e42a742

## Threat Surface Scan

No new network endpoints, auth paths, or file access patterns introduced. This is a pure type-migration within existing package boundaries. T-02-04-02 (medium — 404 handler semantics) verified: `webhooks.Repository.GetWebhook` returns `"webhook not found: %s"` error on `sql.ErrNoRows` — the handler's `if err != nil → 404` path is preserved correctly.

## Known Stubs

None. All webhook operations are fully implemented and wired to the real repository.

## Self-Check

Files modified:
- `webhook/webhook.go` — exists, `go build ./webhook` exits 0
- `webhook/handler.go` — exists, `go build ./webhook` exits 0
- `webhook/delivery.go` — exists, `go build ./webhook` exits 0
- `webhook/webhook_test.go` — exists, `go test -race -count=1 ./webhook/...` exits 0

Commits:
- `3d8cc51` — Task 1: migrate webhook/ core files
- `e42a742` — Task 2: migrate webhook_test.go

## Self-Check: PASSED
