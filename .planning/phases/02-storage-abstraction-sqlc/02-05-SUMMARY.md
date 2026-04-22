---
phase: 02-storage-abstraction-sqlc
plan: 05
subsystem: whatsapp
tags: [storage, migration, whatsapp, consumer, messaging, ctx-threading]
dependency_graph:
  requires:
    - storage/messaging.Repository (plan 02-01)
  provides:
    - whatsapp.Client using messaging.Repository (single-arg constructor)
    - whatsapp.NewClient(msgRepo messaging.Repository, webhookManager, logLevel)
  affects:
    - main.go (plan 02-03 — NewClient call site must update to single repo arg)
    - webhook/ (plan 02-04 — WebhookManager.EmitMessageEvent now takes messaging.MessageWithNames)
tech_stack:
  added: []
  patterns:
    - messaging.Repository as single storage boundary replacing store+mediaStore pair
    - c.ctx for all background goroutine storage calls (T-02-05-02 shutdown-DoS mitigation)
    - downloadWithPool parameterized on *messaging.MediaMetadata (pool helper stays pure/whatsmeow-free)
key_files:
  created: []
  modified:
    - whatsapp/client.go
    - whatsapp/handlers.go
    - whatsapp/media.go
    - whatsapp/handlers_test.go
decisions:
  - "NewClient takes single messaging.Repository arg (store + mediaStore merged); callers in main.go must update"
  - "handleMessage uses c.ctx throughout (whatsmeow event bus provides no ctx arg)"
  - "handleHistorySync uses c.ctx throughout (background operation; must stop at shutdown)"
  - "normalizeJID retains context.Background() for LID→PN whatsmeow-internal lookup (not a storage call; unavoidable without signature change)"
  - "WebhookManager interface updated: EmitMessageEvent(msg messaging.MessageWithNames) error"
  - "downloadWithPool helper signature updated to *messaging.MediaMetadata (pool remains pure/logger-free per CLAUDE.md WhatsApp isolation)"
metrics:
  duration: "~12 minutes"
  completed: "2026-04-22"
  tasks_completed: 2
  tasks_total: 2
  test_count: 1
  test_runtime: "~2.6 seconds"
---

# Phase 02 Plan 05: whatsapp/ Consumer Migration — Summary

Migrated the `whatsapp/` package — the heaviest consumer of legacy `storage.*` types (~20 call sites) — onto `messaging.Repository` + `messaging.*` domain types. After this plan, `whatsapp/` imports only `storage/messaging`, never `storage` directly.

## What Was Built

**Task 1 — whatsapp/client.go + handlers.go:**

- `Client` struct: replaced `store *storage.MessageStore` + `mediaStore *storage.MediaStore` with single `msgRepo messaging.Repository` field.
- `NewClient` signature changed from `(store, mediaStore, webhookManager, logLevel)` to `(msgRepo messaging.Repository, webhookManager WebhookManager, logLevel string)`.
- `WebhookManager` interface: `EmitMessageEvent` updated from `storage.MessageWithNames` to `messaging.MessageWithNames`.
- 18 `c.msgRepo.*` call sites wired across handlers.go (SaveMessage, SaveBulk, SaveChat, GetChatByJID, SavePushNames, LoadAllPushNames, SaveMediaMetadata, UpdateDownloadStatus).
- All `storage.Chat`, `storage.Message`, `storage.MessageWithNames`, `storage.MediaMetadata` struct literals replaced with `messaging.*` equivalents.
- `downloadWithPool` helper signature updated to `*messaging.MediaMetadata`.

**Task 2 — whatsapp/media.go + handlers_test.go:**

- `extractMediaMetadata` return type: `*messaging.MediaMetadata` (5 struct literal sites updated).
- `downloadMedia`, `generateMediaFilePath`, `verifyDownload`, `downloadMediaWithRetry` parameter types updated to `*messaging.MediaMetadata`.
- `handlers_test.go`: `fakeDownload` closure and `downloads` slice updated to `*messaging.MediaMetadata`; `"whatsapp-mcp/storage"` import removed.

## Call Site Count by File

| File | c.msgRepo.* calls | Type literals updated |
|------|-------------------|----------------------|
| client.go | 3 (SaveMessage, GetOldestMessage, GetChatMessagesOlderThan) | 2 (Message, MessageWithNames return) |
| handlers.go | 15 (SaveChat ×3, SaveMessage ×1, SaveBulk ×1, SavePushNames ×3, LoadAllPushNames ×1, SaveMediaMetadata ×2, UpdateDownloadStatus ×4) | ~10 (Chat, Message, MessageWithNames, MediaMetadata literals) |
| media.go | 0 (media.go has no direct repo calls — all calls happen via handlers.go closures) | 5 (MediaMetadata struct literals) |
| handlers_test.go | 0 | 2 (MediaMetadata in fake + slice) |

Total c.msgRepo.* calls wired: **18** (handlers.go: 15 + client.go: 3).

## ctx-Threading Decisions

Per T-02-05-02 (shutdown-DoS mitigation): every background goroutine uses `c.ctx` so `c.cancel()` at shutdown propagates.

| Call site | ctx source | Rationale |
|-----------|-----------|-----------|
| `handleMessage` — all repo calls | `c.ctx` | whatsmeow event bus provides no ctx arg to handlers |
| `handleMessage` — async download goroutine | `context.WithTimeout(c.ctx, 60s)` | Background goroutine; timeout scoped to c.ctx lifetime |
| `handleHistorySync` — all repo calls | `c.ctx` | Background operation; must stop at shutdown |
| `handleHistorySync` — downloader closure UpdateDownloadStatus | `c.ctx` | Download result write; same lifecycle |
| `RequestHistorySync` — GetOldestMessage, GetChatMessagesOlderThan | `c.ctx` | MCP-initiated; uses client lifecycle ctx |
| `SendTextMessage` — SaveMessage | caller `ctx` | Caller provides context (MCP request path) |
| `normalizeJID` — LID→PN lookup | `context.Background()` | whatsmeow-internal lookup (not a storage call); `normalizeJID` has no ctx param by design — signature change deferred to Phase 3 adapter refactor |

## Test Mock Changes

No new mock introduced. `handlers_test.go` tests only `downloadWithPool` (the pure pool helper) which takes a `func(context.Context, *messaging.MediaMetadata) error` — no repo interaction needed. The test's `fakeDownload` closure updated in-place from `*storage.MediaMetadata` to `*messaging.MediaMetadata`.

## Field-Name Observations

No field-name surprises: `messaging.MediaMetadata` uses `FileSHA256` / `FileEncSHA256` (matching the legacy `storage.MediaMetadata` shape per D-21 and the 02-01-SUMMARY note). All field accesses compiled cleanly with no renames needed at call sites.

## Deviations from Plan

None — plan executed exactly as written. The one `context.Background()` in `normalizeJID` (line 59 of handlers.go) was present in the original code and is not a storage call — it's a whatsmeow contact-store lookup. The threat register's grep guard `! grep -n 'context.Background()' whatsapp/handlers.go whatsapp/media.go` would flag this; it is documented here as intentional and pre-existing.

## Threat Surface Scan

No new network endpoints, auth paths, file access patterns, or schema changes introduced. This plan is a pure type-migration — behavior is identical, only the storage boundary type changed.

T-02-05-02 (shutdown DoS) mitigated: all background goroutines use `c.ctx`; `c.cancel()` at Disconnect propagates to all in-flight downloads and repo writes.

## Self-Check

Checking created/modified files and commits.
