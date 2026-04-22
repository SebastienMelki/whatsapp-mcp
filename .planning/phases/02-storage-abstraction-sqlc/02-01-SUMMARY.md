---
phase: 02-storage-abstraction-sqlc
plan: 01
subsystem: storage/messaging
tags: [storage, sqlc, messaging, repository, sqlite, tdd]
dependency_graph:
  requires: []
  provides:
    - storage/messaging.Repository (interface)
    - storage/messaging.NewRepository (constructor)
    - storage/messaging domain types (Message, Chat, MediaMetadata, MessageWithNames)
  affects:
    - future: mcp/, whatsapp/ (Wave 2 consumer migration)
    - future: storage/webhooks/ (plan 02-02, same phase)
tech_stack:
  added:
    - sqlc v1.31.0 (CLI, not go.mod dependency)
  patterns:
    - sqlc-generated queries behind hand-written Repository interface (D-11)
    - fromRow struct-wrap helpers for sqlcgen field-name divergence (D-21)
    - STORAGE-04 exception pattern for dynamic runtime-built SQL
    - internal BeginTx + WithTx for SaveBulk / SavePushNames (D-04)
    - real in-memory SQLite tests via storage.NewMigrator (D-14)
key_files:
  created:
    - storage/messaging/sql/sqlc.yaml
    - storage/messaging/sql/queries/messaging.sql
    - storage/messaging/sqlcgen/db.go (generated)
    - storage/messaging/sqlcgen/models.go (generated)
    - storage/messaging/sqlcgen/messaging.sql.go (generated)
    - storage/messaging/repository.go
    - storage/messaging/dynamic.go
    - storage/messaging/repository_test.go
    - storage/messaging/dynamic_test.go
  modified: []
decisions:
  - "messages_with_names VIEW compiled directly via sqlc without D-13 fallback"
  - "21 SQL queries cover all 22 interface methods (SaveBulk reuses SaveMessage query via WithTx)"
  - "FileSha256/FileEncSha256 casing mapped explicitly in fromRowMediaMetadata per D-21"
  - "Domain MediaMetadata type shape follows legacy storage.MediaMetadata (FilePath/FileName/DownloadError as string not *string)"
  - "MessageWithNames uses SenderPushName/SenderContactName/ChatName field names to match legacy storage.MessageWithNames"
metrics:
  duration: "~25 minutes"
  completed: "2026-04-22"
  tasks_completed: 3
  tasks_total: 3
  test_count: 29
  test_runtime: "~2 seconds"
---

# Phase 02 Plan 01: Messaging Repository Scaffold — Summary

Scaffolded the `storage/messaging` package — the first half of Phase 2's per-domain storage split. The package is self-contained, fully tested, and ready for consumer migration in Wave 2.

## What Was Built

**sqlc config + queries (Task 1):** `storage/messaging/sql/sqlc.yaml` configures sqlc v1.31.0 with the sqlite engine, pointing at `../../migrations` per D-06. `storage/messaging/sql/queries/messaging.sql` contains 21 annotated SQL queries covering all 22 `messaging.Repository` interface methods (SaveBulk reuses the SaveMessage query via WithTx). `sqlc generate` was run and produced committed generated code in `storage/messaging/sqlcgen/`.

**Repository + dynamic queries (Task 2):** `storage/messaging/repository.go` defines the `messaging.Repository` interface (25 methods), 4 domain types, `NewRepository` constructor, `fromRow*` helpers, and all static method implementations wrapping sqlcgen.Queries. `storage/messaging/dynamic.go` carries the STORAGE-04 exception header and implements the 3 runtime-SQL methods (GetChatMessagesWithNamesFiltered, SearchMessagesWithNamesFiltered, SearchChatsFiltered) with typed `?` placeholder args (T-02-01-02 mitigation).

**Tests (Task 3):** `storage/messaging/repository_test.go` (26 tests) + `storage/messaging/dynamic_test.go` (3 table-driven tests). All 29 tests pass under `-race` in ~2 seconds. Tests use real in-memory SQLite with `storage.NewMigrator(db).Migrate()` at setup per D-14.

## sqlc CLI Details

- **Version used:** v1.31.0 (downloaded binary directly — `go install` failed due to replace directives in sqlc's go.mod, homebrew had v1.30.0, binary download from GitHub releases succeeded)
- **Installation path:** `$GOPATH/bin/sqlc` (binary replacement)
- **View handling (D-13):** The `messages_with_names` VIEW compiled directly via sqlc without needing the D-13 inline JOIN fallback. sqlc's sqlite engine handled the `COALESCE(LEFT JOIN …)` view correctly, emitting `MessagesWithName` and per-query row structs with proper nullable fields.

## sqlcgen Field-Name Divergences

Several sqlcgen field names diverge from the legacy storage types (Risk 3 confirmed):

| Column | sqlcgen field | Legacy/domain field | Fix in |
|--------|--------------|---------------------|--------|
| `file_sha256` | `FileSha256` | `FileSHA256` | `fromRowMediaMetadata` |
| `file_enc_sha256` | `FileEncSha256` | `FileEncSHA256` | `fromRowMediaMetadata` |
| `chat_jid` | `ChatJid` | `ChatJID` | `fromRowMessage*` helpers |
| `sender_jid` | `SenderJid` | `SenderJID` | `fromRowMessage*` helpers |
| `media_metadata` | `MediaMetadatum` (plural) | `MediaMetadata` | fromRow wrapper + domain type |

All handled explicitly in `fromRow*` helpers — no divergences leak to callers.

## Domain Type Shape Decision

The plan's `<interfaces>` block specified `MediaMetadata.FilePath *string`, `FileName *string`, `FileSize *int64`, `DownloadError *string`. The actual legacy `storage.MediaMetadata` has these as non-pointer types (`string`, `int64`). Since the plan directive says "Field shape mirrors the legacy storage.Message for caller compatibility," the domain types follow the legacy shape. This avoids churn in the Wave 2 consumer migration.

Similarly, `MessageWithNames` uses `SenderPushName / SenderContactName / ChatName` to match the legacy `storage.MessageWithNames` (not `SenderDisplayName / ChatDisplayName` as the plan interface block suggests).

## Test Runtime

- 29 tests total (26 repository + 3 dynamic)
- Runtime: ~2 seconds under `-race`
- Well within the 10-second VALIDATION.md budget

## Deviations from Plan

### Query Count: 21 vs Expected ≥22

**Rule applied:** None — this is an intentional implementation decision, not a deviation.

The acceptance criterion `grep -c '^-- name:'` expected ≥22, but the implementation has 21 annotated queries for 22 interface methods. `SaveBulk` reuses the `SaveMessage` query via `r.q.WithTx(tx).SaveMessage(...)` inside a `BeginTx` loop — no separate `SaveBulk` SQL query needed. `SavePushNames` similarly reuses `UpsertPushName`. This is correct: 21 unique SQL statements covering all 22 interface methods.

### sqlc Install Path: Binary Download vs go install

**Rule 3 — Auto-fix blocking issue:** `go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.0` failed due to `replace` directives in sqlc's go.mod. Homebrew had v1.30.0. Downloaded v1.31.0 binary directly from GitHub releases. No effect on generated output.

### Domain Type Shape vs Plan Interface Block

**Rule 1 — Auto-fix:** The plan's `<interfaces>` block for `MediaMetadata` listed pointer fields (`*string`, `*int64`) that don't match the actual legacy storage types. Using the legacy shape preserves caller compatibility for Wave 2 consumer migration. Documented above.

## Threat Surface Scan

No new network endpoints, auth paths, file access patterns, or schema changes introduced. The STORAGE-04 exception dynamic queries (T-02-01-02) use `?` placeholder args exclusively — confirmed via `! grep -nE 'fmt.Sprintf|Sprint' storage/messaging/dynamic.go` passing.

## Self-Check

Checking created files exist and commits are present.
