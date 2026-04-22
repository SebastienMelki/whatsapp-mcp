---
phase: 04-webhook-taxonomy-cross-cutting-quality
plan: 03
subsystem: webhook
tags: [webhook, payload, emit, godoc, taxonomy, tdd]
requires:
  - webhook.EventType (04-01)
  - webhook.EventMessageReceived / EventMessageSent (04-01)
  - webhook.WebhookEmitter interface (04-01)
provides:
  - webhook.WebhookManager.Emit(ctx, EventType, any) error — canonical outgoing-webhook path
  - webhook.WebhookManager.dispatch(ctx, WebhookPayload) error — internal fan-out helper
  - webhook.WebhookPayload.EventType typed as webhook.EventType (was plain string)
  - webhook.WebhookPayload.Data relaxed to any (was MessageEventData) — enables payload polymorphism
  - webhook.MessageReceivedPayload / MessageSentPayload — godoc-discoverable type aliases of MessageEventData
  - Uncommented compile-time assertion var _ WebhookEmitter = (*WebhookManager)(nil)
affects:
  - webhook/webhook.go (struct declarations lifted; Emit + dispatch added; EmitMessageEvent shimmed)
  - webhook/delivery.go (string(payload.EventType) coercion for storage DeliveryAttempt)
  - webhook/handler.go (testPayload uses EventMessageReceived constant)
  - webhook/emitter.go (compile-time assertion uncommented)
tech-stack:
  added: []
  patterns:
    - "Per-category payload file with godoc + inline JSON example (D-8) — applied to message.* first; Phase 5 replicates for group.*, call.*, etc."
    - "Deprecated shim pattern: EmitMessageEvent delegates to Emit so upper-layer call sites (whatsapp/handlers_message.go, whatsapp/client.go, main.go, capturingWebhookManager test stub) keep compiling unchanged"
    - "Go type alias (type X = Y) for godoc-discoverable named payload types without forking the struct"
key-files:
  created:
    - webhook/payloads_message.go
    - webhook/payloads_message_test.go
  modified:
    - webhook/webhook.go
    - webhook/webhook_test.go
    - webhook/delivery.go
    - webhook/handler.go
    - webhook/emitter.go
decisions:
  - "EmitMessageEvent's concrete signature on-tree was EmitMessageEvent(msg messaging.MessageWithNames) error — NOT the (ctx, eventType string, payload WebhookPayload) signature asserted in the plan's <interfaces> block. Kept the on-tree signature verbatim (per plan directive 'Do NOT touch whatsapp/handlers_message.go or any other caller') and converted the body into a shim that calls Emit. The plan's Step 1 shim snippet (`payload.EventType = EventType(eventType); return m.dispatch(...)`) is not directly applicable with the real signature — equivalent behavior is achieved by extracting buildMessagePayload into a pure function returning (EventType, MessageEventData) and delegating: `m.Emit(m.ctx, evt, data)`."
  - "buildMessagePayload retyped from method (*WebhookManager) -> pure package-level function, returning (EventType, MessageEventData). No state was used on the receiver, so this is a mechanical refactor that removes an unnecessary binding and makes the new Emit path simpler."
  - "WebhookPayload.Data relaxed from MessageEventData to any. Confirmed safe: only two on-tree construction sites (webhook.go buildMessagePayload, handler.go testPayload) — both still pass MessageEventData. json.Marshal handles any concrete value via reflection."
  - "dispatch signature is dispatch(_ context.Context, WebhookPayload) — takes ctx for future-proofing but currently uses the manager's m.ctx for repo ops and shutdown (unchanged from pre-plan behavior)."
metrics:
  duration: "~10 minutes"
  tasks_completed: 2
  files_changed: 7
  completed: 2026-04-22
---

# Phase 04 Plan 03: Payload File Split + Typed Emit — Summary

Relocate message-payload struct declarations from `webhook/webhook.go` into a per-category file (`webhook/payloads_message.go`) with godoc + inline JSON examples, retype `WebhookPayload.EventType` from plain string to the `webhook.EventType` named type introduced in plan 04-01, add `WebhookManager.Emit(ctx, EventType, any) error` as the canonical dispatch path, and uncomment the compile-time assertion proving `*WebhookManager` satisfies `WebhookEmitter`. Zero call-site changes in upper layers.

## Files Changed

| File                                     | Change      | Purpose                                                                                        |
| ---------------------------------------- | ----------- | ---------------------------------------------------------------------------------------------- |
| `webhook/payloads_message.go`            | **created** | Relocated `WebhookPayload`, `MessageEventData`, `MediaReference` + two type aliases (`MessageReceivedPayload`, `MessageSentPayload`) each with godoc + inline JSON example |
| `webhook/payloads_message_test.go`       | **created** | JSON-tag stability tests (round-trip marshal + tag presence) + alias reflect-equality test     |
| `webhook/webhook.go`                     | modified    | Three structs removed (now in payloads_message.go); `Emit` + `dispatch` added; `EmitMessageEvent` converted into a Deprecated shim delegating to Emit; `buildMessagePayload` refactored to package-level pure function returning `(EventType, MessageEventData)` |
| `webhook/webhook_test.go`                | modified    | Added `TestWebhookManager_Emit_Dispatches` (E2E httptest round-trip) + `TestWebhookManager_Emit_ReturnsMarshalError` (T-04-03-01 no-panic gate) |
| `webhook/delivery.go`                    | modified    | `string(payload.EventType)` coercion where `storage.DeliveryAttempt.EventType` (still plain string) is populated — two sites (success + failure record paths) |
| `webhook/handler.go`                     | modified    | `testPayload.EventType = EventMessageReceived` (typed constant instead of the literal string `"message.received"`) |
| `webhook/emitter.go`                     | modified    | Uncommented `var _ WebhookEmitter = (*WebhookManager)(nil)` — assertion now compiles because `Emit` exists on `*WebhookManager` |

## Execution Log

### Task 1 — RED (commit `1f54f3a`)
`test(04-03): add failing JSON-tag stability + alias tests for message payloads`

Wrote `webhook/payloads_message_test.go` with four tests:
1. `TestWebhookPayload_JSONTagsStable` — envelope tag presence (`id`, `event_type`, `timestamp`, `data`).
2. `TestMessageEventData_JSONTagsStable` — all 12 `MessageEventData` tags.
3. `TestMediaReference_JSONTagsStable` — all 5 `MediaReference` tags.
4. `TestMessagePayloadAliases_SameReflectType` — locks `MessageReceivedPayload` / `MessageSentPayload` as aliases (not redefinitions) via `reflect.TypeOf` equality.

`go test` failed with `undefined: MessageReceivedPayload` / `undefined: MessageSentPayload` — RED confirmed.

### Task 1 — GREEN (commit `93506bb`)
`feat(04-03): relocate message payload structs to payloads_message.go`

Created `webhook/payloads_message.go` with the three structs lifted verbatim (zero field/tag changes) plus `MessageReceivedPayload = MessageEventData` and `MessageSentPayload = MessageEventData` aliases. Godoc on every type with inline JSON example (fenced indented style rendered correctly by `go doc`). Deleted the struct declarations from `webhook.go`, leaving a short breadcrumb comment.

`go build ./...` + `go test -race ./webhook/...` green; `go doc ./webhook MessageReceivedPayload` renders the JSON example block.

### Task 2 — RED (commit `d0368cd`)
`test(04-03): add failing Emit(ctx, EventType, any) dispatch tests`

Added two tests to `webhook/webhook_test.go`:
- `TestWebhookManager_Emit_Dispatches` — register webhook, call `mgr.Emit(ctx, EventMessageReceived, MessageEventData{...})`, wait for httptest server to receive the POST, assert envelope `event_type == "message.received"` + payload `message_id` round-trips through `data`.
- `TestWebhookManager_Emit_ReturnsMarshalError` — T-04-03-01 gate: calling `Emit` with a non-serializable payload (a func value) must NOT panic.

`go test` failed with `mgr.Emit undefined` — RED confirmed.

### Task 2 — GREEN (commit `4baeaa5`)
`feat(04-03): add Emit(ctx, EventType, any) and retype WebhookPayload.EventType`

Changes:
- `webhook/payloads_message.go`: `EventType string` → `EventType EventType`; `Data MessageEventData` → `Data any`. Envelope JSON tags unchanged.
- `webhook/webhook.go`:
  - New `Emit(ctx, evt, payload) error`: builds envelope + delegates to `dispatch`.
  - New `dispatch(ctx, WebhookPayload) error`: extracted fan-out loop (ListWebhooks → matchesEventType filter with `string(payload.EventType)` → non-blocking enqueue with ctx.Done escape).
  - `EmitMessageEvent` converted to a `// Deprecated: use Emit` shim calling `buildMessagePayload(msg)` then `m.Emit(m.ctx, evt, data)`.
  - `buildMessagePayload` converted from a method to a package-level pure function returning `(EventType, MessageEventData)`. No manager state referenced.
- `webhook/delivery.go`: two `string(payload.EventType)` coercions at the `DeliveryAttempt.EventType = …` sites (sqlc-generated attempt struct keeps plain `string`).
- `webhook/handler.go`: `EventType: EventMessageReceived` (typed constant) in the test-delivery payload constructor.
- `webhook/emitter.go`: assertion uncommented — now compiles because `Emit` exists.

Full-repo `go test -race ./...` green; `go vet ./...` clean; zero `go.mau.fi/whatsmeow` hits in `webhook/`.

## Emit / EmitMessageEvent Split Pattern

```go
// Canonical path — new code uses this.
func (m *WebhookManager) Emit(ctx context.Context, evt EventType, payload any) error {
    if err := m.ctx.Err(); err != nil { return nil }  // shutdown safety
    wp := WebhookPayload{ID: uuid.NewString(), EventType: evt, Timestamp: time.Now(), Data: payload}
    return m.dispatch(ctx, wp)
}

// Deprecated shim — existing whatsapp/ callers keep compiling.
// Deprecated: use Emit(ctx, EventType, any) directly.
func (m *WebhookManager) EmitMessageEvent(msg messaging.MessageWithNames) error {
    evt, data := buildMessagePayload(msg)
    return m.Emit(m.ctx, evt, data)
}
```

The shim preserves the exact `EmitMessageEvent(msg messaging.MessageWithNames) error` signature on tree. Phase 5 will retarget `whatsapp/handlers_message.go` to call `Emit` directly, at which point `EmitMessageEvent` can be deleted — this plan deliberately leaves that work for a dedicated call-site migration.

## Deviations from Plan

### [Rule 1 — Bug] Plan's `EmitMessageEvent` signature assumption was wrong

**Found during:** Task 2 action reading.

**Issue:** Plan `<interfaces>` block states:
```
func (m *WebhookManager) EmitMessageEvent(ctx context.Context, eventType string, payload WebhookPayload) error
```
But the actual on-tree signature (verified via `grep -n EmitMessageEvent`) is:
```
func (m *WebhookManager) EmitMessageEvent(msg messaging.MessageWithNames) error
```
The plan's "one-line delegate" snippet (`return m.Emit(ctx, EventType(eventType), payload.Data)`) is therefore unimplementable as written — it presumes a signature that doesn't exist.

**Fix:** Honored the plan's stronger directive ("Do NOT touch whatsapp/handlers_message.go or any other caller. This plan's promise is zero call-site changes.") by keeping the real signature verbatim. The body was rewritten as a shim over `Emit`: extract `buildMessagePayload` into a pure function returning `(EventType, MessageEventData)`, then `EmitMessageEvent` calls `m.Emit(m.ctx, evt, data)`. Semantically identical to what the plan intended.

**Files modified:** `webhook/webhook.go`
**Commit:** `4baeaa5`

### [Rule 1 — Refactor] buildMessagePayload lifted from method to package function

**Found during:** Task 2 GREEN.

**Issue:** The old `(m *WebhookManager).buildMessagePayload(msg)` method doesn't reference any field of `m` — it's a pure translation. Keeping it bound to the receiver only to satisfy shape would have forced the shim to either pre-call the method, then call `Emit`, or to keep `EmitMessageEvent` inlining the build logic (duplicated with Task 2's Emit). Both are worse.

**Fix:** Demoted to `buildMessagePayload(msg messaging.MessageWithNames) (EventType, MessageEventData)` — pure function, returns a pair. `EmitMessageEvent` now reads: `evt, data := buildMessagePayload(msg); return m.Emit(m.ctx, evt, data)`. The method -> function demotion is strictly code simplification; no exported surface changes.

**Files modified:** `webhook/webhook.go`
**Commit:** `4baeaa5`

## Verification

| Check                                                                                | Result |
| ------------------------------------------------------------------------------------ | ------ |
| `go build ./...`                                                                     | PASS   |
| `go test -race ./...` (repo-wide)                                                    | PASS   |
| `go vet ./...`                                                                       | PASS   |
| `go doc ./webhook MessageReceivedPayload` renders "Example JSON"                     | PASS   |
| `grep -q 'EventType EventType.*json:"event_type"' webhook/payloads_message.go`       | PASS   |
| `grep -q 'Data      any       .json:"data"..' webhook/payloads_message.go`           | PASS   |
| `grep -q 'func (m \*WebhookManager) Emit(ctx context.Context, evt EventType, payload any) error' webhook/webhook.go` | PASS |
| `grep -q 'Deprecated: use Emit' webhook/webhook.go`                                  | PASS   |
| `grep -q '^var _ WebhookEmitter = (\*WebhookManager)(nil)$' webhook/emitter.go`      | PASS   |
| `grep -q 'TestWebhookManager_Emit_Dispatches' webhook/webhook_test.go`               | PASS   |
| `git diff --stat whatsapp/ mcp/ main.go`                                             | empty (zero upstream caller changes) |
| `grep -rn 'go.mau.fi/whatsmeow' webhook/`                                            | zero hits |
| `! grep -q 'type WebhookPayload struct' webhook/webhook.go`                          | PASS (relocated) |
| `! grep -q 'type MessageEventData struct' webhook/webhook.go`                        | PASS (relocated) |

## Confirmation: Zero Call-Site Changes

`git diff --stat whatsapp/ mcp/ main.go` is empty across the entire plan. The following files were verified untouched:
- `whatsapp/handlers_message.go` (calls `EmitMessageEvent(msgWithNames)`) — unchanged
- `whatsapp/client.go` (declares `EmitMessageEvent(msg messaging.MessageWithNames) error` in the interface) — unchanged
- `whatsapp/handlers_message_test.go` (`capturingWebhookManager.EmitMessageEvent(m messaging.MessageWithNames)` test stub) — unchanged
- `main.go` — unchanged

This matches the upstream-friendly mandate: the diff stays inside `webhook/`.

## Threat Register Compliance

| Threat ID   | Mitigation                                                                                   | Status |
| ----------- | -------------------------------------------------------------------------------------------- | ------ |
| T-04-03-01  | `TestWebhookManager_Emit_ReturnsMarshalError` asserts `require.NotPanics` on func payload    | PASS   |
| T-04-03-02  | All payload JSON comes from explicit struct tags in `payloads_message.go`; no reflection leak | PASS   |
| T-04-03-03  | `TestMessagePayloadAliases_SameReflectType` locks aliases to MessageEventData                | PASS   |

No new threat surface introduced.

## TDD Gate Compliance

- **RED** (Task 1): commit `1f54f3a` — `test(04-03): add failing JSON-tag stability + alias tests for message payloads`
- **GREEN** (Task 1): commit `93506bb` — `feat(04-03): relocate message payload structs to payloads_message.go`
- **RED** (Task 2): commit `d0368cd` — `test(04-03): add failing Emit(ctx, EventType, any) dispatch tests`
- **GREEN** (Task 2): commit `4baeaa5` — `feat(04-03): add Emit(ctx, EventType, any) and retype WebhookPayload.EventType`
- REFACTOR: not needed; implementations are minimal.

## Downstream Unblocks

- **04-04..04-09** can now emit any typed event via the canonical `Emit(ctx, EventType, any) error` path; no further shims needed.
- Phase 5 call-site migration (`whatsapp/handlers_message.go` → `webhookEmitter.Emit(...)`) is purely a rename of invocation; `EmitMessageEvent` can be deleted once migrated.
- Adding new payload categories (group, call, presence) follows the `payloads_message.go` template: one file per category, godoc + inline JSON example, named alias per EventType constant.

## Self-Check: PASSED

- `webhook/payloads_message.go` FOUND
- `webhook/payloads_message_test.go` FOUND
- `webhook/webhook.go` FOUND (modified — three structs absent, `Emit` + `dispatch` present)
- `webhook/webhook_test.go` FOUND (modified — `TestWebhookManager_Emit_Dispatches` present)
- `webhook/delivery.go` FOUND (modified — `string(payload.EventType)` coercion present)
- `webhook/handler.go` FOUND (modified — `EventType: EventMessageReceived`)
- `webhook/emitter.go` FOUND (modified — assertion uncommented)
- Commit `1f54f3a` FOUND in git log
- Commit `93506bb` FOUND in git log
- Commit `d0368cd` FOUND in git log
- Commit `4baeaa5` FOUND in git log
