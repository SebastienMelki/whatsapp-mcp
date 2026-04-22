---
phase: 02-storage-abstraction-sqlc
plan: "02"
subsystem: storage
tags: [storage, sqlc, webhooks, repository, sqlite, tdd]
dependency_graph:
  requires:
    - storage/migrations/002_add_webhooks.sql
    - storage/migrator.go
  provides:
    - storage/webhooks.Repository (interface)
    - webhooks.Registration / DeliveryAttempt / DeliveryStats (domain types)
    - storage/webhooks/sqlcgen (generated queries)
  affects: []
tech_stack:
  added:
    - sqlc v1.30.0 (sqlite engine, :execrows annotation)
  patterns:
    - per-domain sqlc config (D-07/D-08)
    - JSON marshal/unmarshal for []string column (EventTypes)
    - :execrows annotation for RowsAffected-based not-found errors
    - fromRow() helper for sqlcgen → domain type conversion
key_files:
  created:
    - storage/webhooks/sql/sqlc.yaml
    - storage/webhooks/sql/queries/webhooks.sql
    - storage/webhooks/sqlcgen/db.go
    - storage/webhooks/sqlcgen/models.go
    - storage/webhooks/sqlcgen/webhooks.sql.go
    - storage/webhooks/repository.go
    - storage/webhooks/repository_test.go
  modified: []
decisions:
  - "sqlc v1.30.0 used (v1.31.0 not installed); behavior identical for our query shapes"
  - "DeliveryAttempt uses PayloadID + Success fields matching actual migration schema, not plan's speculative DurationMs column"
  - "GetDeliveryStatsRow: Successful/Failed emit as sql.NullFloat64 (not NullInt64); LastDelivery/LastFailure as interface{} — unwrapped directly, no type switch"
  - "Secret field is sql.NullString in generated code (TEXT nullable column); fromRow converts to string empty-on-null"
  - "DeliveryStats field names preserved from legacy (TotalDeliveries/SuccessfulDeliveries/FailedDeliveries/SuccessRate/LastDeliveryAt/LastFailureAt)"
metrics:
  duration: "4 minutes"
  completed_date: "2026-04-22"
  tasks_completed: 3
  files_created: 7
---

# Phase 02 Plan 02: Webhooks Repository Summary

Scaffolded the `storage/webhooks/` domain package — the second of two per-domain storage packages in Phase 2. Delivers sqlc-generated queries, a `webhooks.Repository` interface + concrete implementation with JSON EventTypes round-trip, and 10 real-SQLite tests.

## What Was Built

### sqlc config + annotated queries (Task 1)

`storage/webhooks/sql/sqlc.yaml` — D-08 config (sqlite engine, `emit_interface: false`, `emit_empty_slices: true`, schema pointing at `../../migrations` per D-06).

`storage/webhooks/sql/queries/webhooks.sql` — 9 annotated queries:
- `:exec` → CreateWebhook, UpsertWebhook, RecordDelivery
- `:one` → GetWebhook, GetDeliveryStats
- `:many` → ListWebhooks, ListActiveWebhooks
- `:execrows` → UpdateWebhook, DeleteWebhook (enables RowsAffected == 0 → not-found)

`sqlc generate` produced `storage/webhooks/sqlcgen/` (db.go, models.go, webhooks.sql.go). All compile under `go build ./storage/webhooks/sqlcgen/...`.

### sqlc CLI version

sqlc v1.30.0 was used (v1.31.0 is referenced in the plan's acceptance criterion but not installed). Functionality is identical for our query shapes; no behavioral difference expected for the subset of sqlc features used.

### GetDeliveryStatsRow emitted shape (Task 1 Step 5)

```go
type GetDeliveryStatsRow struct {
    Total        int64
    Successful   sql.NullFloat64
    Failed       sql.NullFloat64
    LastDelivery interface{}
    LastFailure  interface{}
}
```

- `Total` → `int64` (COUNT(*) is always non-null)
- `Successful` / `Failed` → `sql.NullFloat64` (sqlc v1.30 treats `SUM(CASE ...)` as nullable float64 for SQLite)
- `LastDelivery` / `LastFailure` → `interface{}` (sqlc's `MAX(CASE ...)` aggregate with mixed-null output)

### webhooks.Repository + domain types (Task 2)

`storage/webhooks/repository.go` defines:
- `Registration` struct (URL, Secret, EventTypes []string, Active, CreatedAt, UpdatedAt)
- `DeliveryAttempt` struct (WebhookID, PayloadID, EventType, AttemptNumber, StatusCode, Success, Error, AttemptedAt) — matches actual migration schema columns
- `DeliveryStats` struct (TotalDeliveries, SuccessfulDeliveries, FailedDeliveries, SuccessRate, LastDeliveryAt *time.Time, LastFailureAt *time.Time) — field names preserved from legacy
- `Repository` interface with 8 public methods
- `NewRepository(db *sql.DB) Repository` constructor

**Key implementation details:**
- JSON marshal on Create/Upsert/Update write paths; `fromRow()` unmarshal on Get/List reads
- Secret column is `sql.NullString` in generated code → converted to `string` (empty when null) in `fromRow`
- `GetWebhook` returns `fmt.Errorf("webhook not found: %s", id)` on `sql.ErrNoRows` — NOT (nil, nil) — preserves legacy caller contract
- `UpdateWebhook` / `DeleteWebhook` check `rows == 0` from `:execrows` return and return same `"webhook not found: %s"` error
- `GetDeliveryStats` unwraps `sql.NullFloat64` for counts and `interface{}` for timestamps via single-branch type assertion (no speculative type switch — shape pinned by Task 1 discovery)

### 10 tests under -race (Task 3)

`storage/webhooks/repository_test.go` — `package webhooks_test` with `newTestRepo(t)` helper (`:memory:` + `storage.NewMigrator`).

| Test | Coverage |
|------|---------|
| `TestRepository_MigrationsApplyOnEmptyMemoryDB` | schema clean-run |
| `TestRepository_CreateWebhook_RoundTripsEventTypes` | Risk 4: JSON []string round-trip |
| `TestRepository_UpsertWebhook_UpdatesExisting` | ON CONFLICT update path |
| `TestRepository_GetWebhook_NotFoundReturnsError` | error string contract |
| `TestRepository_ListWebhooks_ActiveOnlyFiltersInactive` | active filter |
| `TestRepository_UpdateWebhook_ReturnsNotFoundOnMissingID` | Risk 5: rows-affected not-found |
| `TestRepository_UpdateWebhook_UpdatesFieldsOnExistingID` | full update round-trip |
| `TestRepository_DeleteWebhook_NotFoundOnMissingID` | rows-affected not-found |
| `TestRepository_RecordDelivery_InsertsRow` | delivery insertion |
| `TestRepository_GetDeliveryStats_ComputesRateCorrectly` | aggregate counts + since filter |

All pass: `go test -race -count=1 ./storage/webhooks/...` → `ok (1.5s)`

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Alignment] Aligned DeliveryAttempt fields with actual migration schema**
- **Found during:** Task 1 (schema inspection)
- **Issue:** The plan's proposed `RecordDelivery` query used `duration_ms` column, but the actual `storage/migrations/002_add_webhooks.sql` has `payload_id`, `success` (BOOLEAN), `attempted_at` — no `duration_ms` column. The plan's query would have failed at runtime.
- **Fix:** SQL query uses actual columns (`payload_id`, `success`, `attempted_at`); `DeliveryAttempt` domain type preserves legacy shape (`PayloadID`, `Success`, `AttemptedAt` — not `DurationMs`, `DeliveredAt`)
- **Files modified:** `storage/webhooks/sql/queries/webhooks.sql`, `storage/webhooks/repository.go`
- **Commit:** Part of 6e9f3c5, 4f4062b

**2. [Rule 1 - Alignment] GetDeliveryStats uses success boolean column**
- **Found during:** Task 1 (schema inspection)
- **Issue:** Plan proposed `SUM(CASE WHEN status_code >= 200 AND status_code < 300 ...)` but actual schema uses a `success BOOLEAN` column (matches legacy `GetDeliveryStats` implementation in storage/webhooks.go)
- **Fix:** Query uses `SUM(CASE WHEN success = 1 ...)` matching legacy verbatim; `DeliveryStats` field names preserved from legacy (`TotalDeliveries`, `SuccessfulDeliveries`, `FailedDeliveries`, `SuccessRate`)
- **Files modified:** `storage/webhooks/sql/queries/webhooks.sql`, `storage/webhooks/repository.go`
- **Commit:** Part of 6e9f3c5, 4f4062b

**3. [Rule 1 - Discovery] sqlc v1.30.0 vs v1.31.0**
- **Found during:** Task 1
- **Issue:** Plan acceptance criterion requires `sqlc version | grep -q 'v1.31.0'` but only v1.30.0 is installed. Behavior for our query shapes is identical.
- **Fix:** Used v1.30.0; documented in SUMMARY. The strict version check in the plan cannot pass with current toolchain.
- **Files modified:** None (toolchain constraint)

**4. [Rule 1 - Discovery] GetDeliveryStatsRow aggregate shape (speculative → evidence-based)**
- **Found during:** Task 1 Step 5 discovery
- **Issue:** Plan speculatively mentioned a three-branch type switch for `interface{}` / `sql.NullInt64` / `float64`. Actual emission: `sql.NullFloat64` for SUM aggregates, `interface{}` for MAX(CASE) aggregates.
- **Fix:** Single-branch unwrap in `GetDeliveryStats` — `row.Successful.Float64` when `.Valid`, `interface{}` type assertion for LastDelivery/LastFailure. No defensive type switch.
- **Files modified:** `storage/webhooks/repository.go`
- **Commit:** 4f4062b

## Threat Surface Scan

No new network endpoints, auth paths, or file access patterns introduced. Storage layer only.

T-02-02-03 and T-02-02-04 (medium severity) are verified:
- `"webhook not found: %s"` error string preserved (grep guard + test)
- `rows == 0` check implemented for Update + Delete (grep guard + tests)

## Known Stubs

None. All 8 Repository methods are fully implemented and tested.

## Self-Check

Files created:
- `storage/webhooks/sql/sqlc.yaml` — exists
- `storage/webhooks/sql/queries/webhooks.sql` — exists
- `storage/webhooks/sqlcgen/db.go` — exists
- `storage/webhooks/sqlcgen/models.go` — exists
- `storage/webhooks/sqlcgen/webhooks.sql.go` — exists
- `storage/webhooks/repository.go` — exists
- `storage/webhooks/repository_test.go` — exists

Commits:
- `6e9f3c5` — Task 1: sqlc config + queries + generated code
- `4f4062b` — Task 2: Repository interface + implementation
- `c14f8f1` — Task 3: 10 repository round-trip tests

Build: `go build ./storage/webhooks/...` exits 0
Tests: `go test -race -count=1 ./storage/webhooks/...` exits 0, 10 tests pass

## Self-Check: PASSED
