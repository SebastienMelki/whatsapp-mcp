---
phase: 04-webhook-taxonomy-cross-cutting-quality
plan: 01
subsystem: webhook
tags: [webhook, taxonomy, go, tdd]
requires: []
provides:
  - webhook.EventType (named string)
  - webhook.EventMessageReceived, webhook.EventMessageSent constants
  - webhook.EventType.Category() helper
  - webhook.WebhookEmitter interface
affects: []
tech-stack:
  added: []
  patterns:
    - "Named string type for event taxonomy (vs alias) — enables exhaustive lint"
    - "Typed-interface + commented compile-time assertion pattern to defer implementation to a later plan without breaking the tree"
key-files:
  created:
    - webhook/events.go
    - webhook/emitter.go
    - webhook/events_test.go
  modified: []
decisions:
  - "Compile-time assertion var _ WebhookEmitter = (*WebhookManager)(nil) is intentionally commented; Emit lands on WebhookManager in plan 04-03"
  - "Same-package test (package webhook) chosen over package webhook_test to match webhook/webhook_test.go convention and allow reflect-based named-type assertion"
metrics:
  duration: "~4 minutes"
  tasks_completed: 2
  files_changed: 3
  completed: 2026-04-22
---

# Phase 04 Plan 01: Typed Webhook Event Taxonomy — Summary

Establish `webhook.EventType` named string + message.* constants + `Category()` helper + `WebhookEmitter` interface via RED/GREEN TDD; zero behavioural change, pure additive scaffolding for plans 04-02..04-09.

## Files Added

| File                      | Bytes | Purpose                                                              |
| ------------------------- | ----- | -------------------------------------------------------------------- |
| `webhook/events.go`       | 744   | `type EventType string` + `EventMessageReceived`/`EventMessageSent` + `Category()` |
| `webhook/emitter.go`      | 638   | `WebhookEmitter` interface + commented compile-time assertion        |
| `webhook/events_test.go`  | 2330  | Four `TestEventType_*` contract tests (table-driven, testify/assert) |

## Execution Log

### Task 1 — RED (commit `c0f7e55`)
`test(04-01): add failing Category() contract tests for typed EventType`

Wrote `webhook/events_test.go` with four tests:
1. `TestEventType_Category_SplitsOnFirstDot` — pins first-dot-only semantics (`call.incoming.reject` → `call`)
2. `TestEventType_Category_NoDotReturnsWhole` — empty and bare-category fallback
3. `TestEventType_Constants` — pins wire-format strings `"message.received"` / `"message.sent"`
4. `TestEventType_IsNamedType` — `reflect.TypeOf(EventType("")).Name() == "EventType"` guards against future `type EventType = string` alias regression

`go test ./webhook/...` failed with `undefined: EventType` — RED phase confirmed.

### Task 2 — GREEN (commit `f946aeb`)
`feat(04-01): add typed EventType taxonomy and WebhookEmitter interface`

Created `webhook/events.go` (named string + two constants + `Category()` using `strings.IndexByte`) and `webhook/emitter.go` (`WebhookEmitter` interface, commented compile-time assertion with plan 04-03 pointer).

Verification: `go test -race ./webhook/...` → OK, `go vet ./webhook/...` → OK, `go build ./...` → OK.

## Intentional Commented Compile-Time Assertion

`webhook/emitter.go` ends with:

```go
// Compile-time assertion that WebhookManager satisfies WebhookEmitter.
// NOTE: Emit is implemented on WebhookManager in plan 04-03; until then this
// assertion is commented out to keep the tree green. Uncomment in 04-03.
// var _ WebhookEmitter = (*WebhookManager)(nil)
```

`Emit(ctx, EventType, any) error` is NOT yet implemented on `WebhookManager` — it lands in plan 04-03 together with the retyped `WebhookPayload.EventType` and typed payload structs (per D-1 / D-8). Keeping the assertion commented leaves the repo green between plans while making the dependency explicit for the 04-03 executor.

## Downstream Dependencies

- **04-02** (filter dot-boundary prefix fix) depends on `EventType` + `Category()` existing here.
- **04-03** (payload split + Emit implementation) uncomments the compile-time assertion and retypes `WebhookPayload.EventType` from `string` to `EventType`.
- **04-04..04-09** each consume the stable taxonomy without needing to re-declare.

## Deviations from Plan

None — plan executed exactly as written. Both tasks green on first attempt; RED phase produced the expected `undefined: EventType` compilation failure under `go test` (rather than `go build ./webhook/...`, since `go build` does not include `_test.go` files — the underlying RED signal is identical).

## Verification

| Check                                                                        | Result    |
| ---------------------------------------------------------------------------- | --------- |
| `go test -race ./webhook/...`                                                | PASS      |
| `go vet ./webhook/...`                                                       | PASS      |
| `go build ./...`                                                             | PASS      |
| `grep -rn 'go.mau.fi/whatsmeow' webhook/events.go webhook/emitter.go webhook/events_test.go` | zero hits |
| All 9 acceptance criteria from Task 2                                        | PASS      |

## TDD Gate Compliance

- RED commit present: `c0f7e55` (`test(04-01): ...`)
- GREEN commit present: `f946aeb` (`feat(04-01): ...`)
- REFACTOR: not needed; implementations are minimal.

## Self-Check: PASSED

- `webhook/events.go` FOUND
- `webhook/emitter.go` FOUND
- `webhook/events_test.go` FOUND
- Commit `c0f7e55` FOUND in git log
- Commit `f946aeb` FOUND in git log
