---
phase: 02-storage-abstraction-sqlc
plan: "03"
subsystem: main+mcp
tags: [storage, migration, wiring, main, mcp, messaging, webhooks]
dependency_graph:
  requires:
    - storage/messaging.Repository (plan 01)
    - storage/webhooks.Repository (plan 02)
  provides:
    - main.go wiring via messaging.Repository + webhooks.Repository
    - mcp/ package consuming messaging.Repository exclusively
  affects:
    - webhook/ (plans 04 — NewWebhookManager + NewHandler signatures)
    - whatsapp/ (plan 05 — NewClient signature + RequestHistorySync return type)
tech_stack:
  added: []
  patterns:
    - context.Background() at startup for UpsertWebhook (Risk 11 mitigation)
    - ctx threading through mcp/ tool handlers → msgRepo calls
    - Inlined sender display name in handleLoadMoreMessages (cross-plan type bridge)
key_files:
  created: []
  modified:
    - main.go
    - mcp/server.go
    - mcp/handlers.go
    - mcp/resources.go
decisions:
  - "main.go keeps storage.InitDB() unchanged per CONTEXT Open Question 1 recommendation"
  - "handleLoadMoreMessages inlines sender display name logic — whatsapp.Client.RequestHistorySync still returns storage.MessageWithNames until Plan 05; inlined per D-12 field-name parity to allow mcp/ standalone build"
  - "context.Background() passed to whRepo.UpsertWebhook at main() startup (no parent ctx available; idiomatic per Risk 11)"
metrics:
  duration: "~4 minutes"
  completed: "2026-04-22"
  tasks_completed: 2
  tasks_total: 2
  files_modified: 4
---

# Phase 02 Plan 03: main.go + mcp/ Consumer Migration — Summary

Migrated `main.go` wiring and the `mcp/` package off legacy `storage.*` concrete stores onto the new `messaging.Repository` and `webhooks.Repository` interfaces introduced in Plans 01 and 02.

## What Was Built

### Task 1: main.go wiring migration (`f94769e`)

**Import changes:** Added `whatsapp-mcp/storage/messaging` and `whatsapp-mcp/storage/webhooks`; retained `whatsapp-mcp/storage` for `storage.InitDB()` (unchanged per Open Question 1).

**Store constructors replaced (3 → 2):**
- `storage.NewMessageStore(db)` → `msgRepo := messaging.NewRepository(db)`
- `storage.NewMediaStore(db)` → (deleted — media ops folded into messaging.Repository)
- `storage.NewWebhookStore(db)` → `whRepo := webhooks.NewRepository(db)`

**Webhook registration struct:** `storage.WebhookRegistration{...}` → `webhooks.Registration{...}` (same fields, D-12 preserved)

**UpsertWebhook ctx arg:** `webhookStore.UpsertWebhook(primaryWebhook)` → `whRepo.UpsertWebhook(context.Background(), primaryWebhook)` per Risk 11 recommendation.

**Downstream constructor call sites updated:**
- `webhook.NewWebhookManager(webhookStore, ...)` → `webhook.NewWebhookManager(whRepo, ...)`
- `whatsapp.NewClient(store, mediaStore, webhookManager, logLevel)` → `whatsapp.NewClient(msgRepo, webhookManager, logLevel)`
- `mcp.NewMCPServer(waClient, store, mediaStore, timezone)` → `mcp.NewMCPServer(waClient, msgRepo, timezone)`
- `webhook.NewHandler(webhookManager, webhookStore, apiKey)` → `webhook.NewHandler(webhookManager, whRepo, apiKey)`

**Net diff:** 11 insertions, 10 deletions in main.go.

### Task 2: mcp/ package migration (`26a0a08`)

**mcp/server.go:** MCPServer struct drops `store *storage.MessageStore` and `mediaStore *storage.MediaStore`; adds `msgRepo messaging.Repository`. `NewMCPServer` signature reduced from 4 params to 3 (mediaStore arg removed). Import changed from `whatsapp-mcp/storage` to `whatsapp-mcp/storage/messaging`.

**mcp/handlers.go — 5 call sites updated:**
| Before | After |
|--------|-------|
| `m.store.ListChats(int(limit))` | `m.msgRepo.ListChats(ctx, int(limit))` |
| `m.store.GetChatMessagesWithNamesFiltered(chatJID, ...)` | `m.msgRepo.GetChatMessagesWithNamesFiltered(ctx, chatJID, ...)` |
| `m.store.GetChatMessagesWithNames(chatJID, ...)` | `m.msgRepo.GetChatMessagesWithNames(ctx, chatJID, ...)` |
| `m.store.SearchMessagesWithNamesFiltered(query, ...)` | `m.msgRepo.SearchMessagesWithNamesFiltered(ctx, query, ...)` |
| `m.store.SearchChatsFiltered(search, ...)` | `m.msgRepo.SearchChatsFiltered(ctx, search, ...)` |

**Type renames in handlers.go (2 function signatures):**
- `getDisplayName(chat storage.Chat)` → `getDisplayName(chat messaging.Chat)`
- `getSenderDisplayName(msg storage.MessageWithNames)` → `getSenderDisplayName(msg messaging.MessageWithNames)`

**mcp/resources.go — 1 call site updated:**
- `m.mediaStore.GetMediaMetadata(messageID)` → `m.msgRepo.GetMediaMetadata(ctx, messageID)`

**Context threading:** All `m.msgRepo.*` calls receive the `ctx context.Context` parameter from the MCP tool-handler closure — properly threaded, not `context.Background()`.

## Expected Remaining Build Errors (mid-wave per D-19)

```
./main.go:115: cannot use whRepo (webhooks.Repository) as *storage.WebhookStore in webhook.NewWebhookManager
./main.go:141: not enough arguments in call to whatsapp.NewClient
./main.go:177: not enough arguments in call to mcp.NewMCPServer
./main.go:221: cannot use whRepo (webhooks.Repository) as *storage.WebhookStore in webhook.NewHandler
```

These are ONLY downstream signature mismatches — Plans 04 (webhook/) and 05 (whatsapp/) will resolve them. Plan 06 is the end-to-end build/test gate.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] handleLoadMoreMessages type mismatch — inlined sender display name**

- **Found during:** Task 2 — `go build ./mcp/...` after updating `getSenderDisplayName` to accept `messaging.MessageWithNames`
- **Issue:** `m.wa.RequestHistorySync` returns `[]storage.MessageWithNames` (whatsapp/ not yet migrated — Plan 05 owns that). The `getSenderDisplayName` helper was updated to `messaging.MessageWithNames`, causing a type mismatch at the call site in `handleLoadMoreMessages`.
- **Fix:** Inlined the sender display name priority logic (ContactName > PushName > JID) directly in `handleLoadMoreMessages` with a comment explaining the cross-plan bridge. Field names are identical per D-12, so no semantic change. `getSenderDisplayName` helper remains as `messaging.MessageWithNames` for all other call sites.
- **Files modified:** `mcp/handlers.go`
- **Commit:** `26a0a08`

## Threat Surface Scan

No new network endpoints, auth paths, or file access patterns introduced. This is a pure wiring/type migration — existing endpoint handlers and their security properties are preserved verbatim.

T-02-03-01 (type confusion): Confirmed resolved — compiler enforces type boundaries. `go build ./mcp/...` exits 0.
T-02-03-02 (field-name drift): Confirmed — field names preserved verbatim per D-12 (ChatJID, SenderJID, SenderPushName, SenderContactName, ChatName — all identical between storage.* and messaging.* types).
T-02-03-03 (ctx gaps): Confirmed — all `m.msgRepo.*` calls use the handler's `ctx` parameter; `context.Background()` only used in main() startup (UpsertWebhook) where no parent ctx exists.

## Known Stubs

None — all migrated call sites wire to the real `messaging.Repository` implementation from Plan 01.

## Self-Check: PASSED

All files exist. Commits f94769e (Task 1) and 26a0a08 (Task 2) verified. No file deletions. `go build ./mcp/...` exits 0. `gofmt -l main.go` returns empty.
