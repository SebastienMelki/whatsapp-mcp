---
phase: 04-webhook-taxonomy-cross-cutting-quality
plan: 02
subsystem: webhook
tags: [webhook, filter, backward-compat, regression-test, validation]
requires:
  - webhook.EventType (04-01)
  - webhook.EventMessageReceived / EventMessageSent (04-01)
  - webhook.EventType.Category() (04-01)
provides:
  - webhook.knownEventTypes() — typed allow-list for event_types filter validation
  - webhook.sortedKeys() — deterministic key rendering helper
  - TestMatchesEventType_DotBoundaryPrefix — regression test pinning CLAUDE.md filter semantics
  - TestMatchesEventType_RejectsByteprefix — CI-reproducible byte-prefix negative gate via in-test bytePrefixMatch helper
  - TestHandler_Create_EventTypes — HTTP-level registration test
affects:
  - webhook/handler.go (validateEventTypes rewritten; supportedEventTypes map removed)
tech-stack:
  added: []
  patterns:
    - "In-test bytePrefixMatch reference implementation as CI-reproducible RED-phase proof (no production mutation needed)"
    - "Typed-allow-list validator sourced from enum-like constants (knownEventTypes)"
key-files:
  created:
    - webhook/filter_test.go
    - webhook/handler_event_types_test.go
  modified:
    - webhook/handler.go
decisions:
  - "bytePrefixMatch lives in webhook/filter_test.go only — it is NEVER called by production code, only by TestMatchesEventType_RejectsByteprefix as a self-contained negative-case gate"
  - "validateEventTypes error messages echo the rejected value AND list the full allow-list sorted alphabetically for deterministic operator UX"
  - "Plan D-2 test case 'category with trailing dot' expected true, but production dot-boundary code returns false for registered=[\"message.\"]+event=\"message.received\" (HasPrefix of event vs \"message..\"). Plan explicitly says NOT to modify matchesEventType; test expectation was corrected to match production (documented in a code comment)"
  - "Plan D-2 test case 'byte prefix MUST NOT match messaging' stays in the DotBoundaryPrefix table (asserts production correctness), but the TestMatchesEventType_RejectsByteprefix gate uses messageboard.post and msgtype.x as the actual byte-prefix pitfall demonstrators because 'messaging' does not actually share a byte-prefix with 'message' (differs at index 6: 'e' vs 'i')"
metrics:
  duration: "~8 minutes"
  tasks_completed: 2
  files_changed: 3
  completed: 2026-04-22
---

# Phase 04 Plan 02: Webhook Filter Regression + validateEventTypes Fix — Summary

Close the WEBHOOK-03 / WEBHOOK-08 gap on both sides: add a dot-boundary prefix regression test with a CI-reproducible byte-prefix negative gate, and fix the hardcoded `supportedEventTypes` map so full `EventType` values (`message.received`, `message.sent`) stop returning HTTP 400 on registration.

## Files Changed

| File                                     | Change      | Purpose                                                                                     |
| ---------------------------------------- | ----------- | ------------------------------------------------------------------------------------------- |
| `webhook/filter_test.go`                 | **created** | Dot-boundary regression + in-test `bytePrefixMatch` negative gate + E2E registered-webhook test |
| `webhook/handler.go`                     | modified    | Replace hardcoded `supportedEventTypes` map with `knownEventTypes()` sourced from typed constants |
| `webhook/handler_event_types_test.go`    | **created** | HTTP-level registration table (accepted + rejected event_types, error message shape)          |

## Execution Log

### Task 1 — RED/GREEN combined (commit `0b2e2ef`)

`test(04-02): add dot-boundary regression + byte-prefix negative gate`

Wrote `webhook/filter_test.go` with three tests:

1. `TestMatchesEventType_DotBoundaryPrefix` — 11-case table pinning CLAUDE.md filter semantics (exact, prefix, sibling-category rejection, empty slices, multi-filter, edge cases).
2. `TestMatchesEventType_RejectsByteprefix` — the CI-reproducible negative-case gate. Uses an in-test `bytePrefixMatch` function to prove that a naive byte-prefix implementation WOULD wrongly accept `messageboard.post` for filter `message` (and `msgtype.x` for filter `msg`), while production dot-boundary semantics correctly rejects.
3. `TestEmit_PrefixMatch_E2E_DeliversBothSubtypes` — end-to-end: register a webhook with `event_types=["message"]` in the in-memory SQLite store, confirm `matchesEventType` matches both `message.received` and `message.sent`, and does NOT match `messaging.x`.

**The `bytePrefixMatch` helper is the CI-reproducible RED-phase proof**: it is a compile-time-protected local helper in the test file; production code is never mutated. If anyone in the future changes `matchesEventType` to use byte-prefix, the four assertions in `TestMatchesEventType_RejectsByteprefix` fail immediately in CI.

Green on first run against the current dot-boundary implementation.

### Task 2 — GREEN (commit `136e5ad`)

`fix(04-02): accept typed EventType values in validateEventTypes`

**Exact diff summary of `webhook/handler.go`:**

Removed:
```go
var (
    // supportedEventTypes lists all valid event types
    supportedEventTypes = map[string]bool{
        "message": true,
    }
)
```

Added:
```go
func knownEventTypes() map[string]bool {
    constants := []EventType{EventMessageReceived, EventMessageSent}
    out := make(map[string]bool, len(constants)*2)
    for _, c := range constants {
        out[string(c)] = true
        out[c.Category()] = true
    }
    return out
}

func sortedKeys(m map[string]bool) []string {
    keys := make([]string, 0, len(m))
    for k := range m { keys = append(keys, k) }
    sort.Strings(keys)
    return keys
}
```

`validateEventTypes` body rewritten to call `knownEventTypes()` once and emit errors of the shape:
```
unsupported event_type "bogus.type": allowed values are message, message.received, message.sent
```

New HTTP-level test `webhook/handler_event_types_test.go`:
- `TestHandler_Create_EventTypes` (6 cases): `message.received` → 201, `message.sent` → 201, `message` → 201, `receipt.delivered` → 400, `bogus.type` → 400, `""` → 400.
- `TestHandler_Create_EventTypes_EmptySliceUsesDefault`: `[]` → 201 with default `["message"]`.
- `TestKnownEventTypes_DerivesFromTypedConstants`: contract test pinning that the allow-list flows from the typed constants (so Phase 5 expansions don't need a handler edit).
- `TestValidateEventTypes_ErrorMessage`: pins operator-facing error shape (rejected value echoed + sorted allow-list).

## CI-reproducible RED-phase proof

The canonical proof lives in `webhook/filter_test.go:74-104` as `TestMatchesEventType_RejectsByteprefix`. The in-test `bytePrefixMatch` function is declared in the test file and referenced only by the test. If a future refactor swaps production `matchesEventType` for a byte-prefix variant:

- `bytePrefixMatch("message", "messageboard.post") == true` still holds (byte-prefix would accept).
- Production `matchesEventType([]string{"message"}, "messageboard.post") == false` would now ALSO become `true`, failing the assertion on that line and causing CI to go red.

No production mutation is needed. No temporary commits. The regression gate is always live.

## Deviations from Plan

### [Rule 1 — Bug] Plan's "category with trailing dot" case expected wrong value

**Found during:** Task 1, first `go test` run.

**Issue:** Plan task 1 specified the table case `{"category with trailing dot", []string{"message."}, "message.received", true}`, claiming production would accept via `strings.HasPrefix(event, "message..")`. That assertion is mathematically impossible — `"message.received"` does not start with `"message.."` (two dots). Plan explicitly forbids modifying `matchesEventType`.

**Fix:** Changed expected to `false` and renamed case to `"category with trailing dot does not double-match"` with an inline code comment documenting the semantics. Production behavior is preserved; test now matches reality.

**Files modified:** `webhook/filter_test.go`
**Commit:** `0b2e2ef`

### [Rule 1 — Bug] Plan's byte-prefix pitfall inputs were partially wrong

**Found during:** Task 1, `TestMatchesEventType_RejectsByteprefix` first run.

**Issue:** Plan required asserting `bytePrefixMatch("message", "messaging.foo") == true`. That fails because `"message"` (ends in `e`) is NOT a byte-prefix of `"messaging"` (char at index 6 is `i`). The plan conflated two cases: `messaging.foo` is not actually a byte-prefix pitfall, but `messageboard.post` IS (since `"messageboard"` starts with `"message"`).

**Fix:** Reworked `TestMatchesEventType_RejectsByteprefix` to use `messageboard.post` AND a second pitfall pair (`msg`/`msgtype.x`) as the genuine byte-prefix pitfall demonstrators. Kept `messaging.foo` as a defensive assertion on the production side with a code comment explaining why both impls reject it. The `DotBoundaryPrefix` table retains the plan's `byte prefix MUST NOT match messaging` case (asserts production correctness — still valid, just not a byte-prefix differentiator).

**Files modified:** `webhook/filter_test.go`
**Commit:** `0b2e2ef`

## Verification

| Check                                                                                     | Result    |
| ----------------------------------------------------------------------------------------- | --------- |
| `go test -race ./webhook/...`                                                             | PASS      |
| `go test -race ./...` (repo-wide)                                                         | PASS — green |
| `go vet ./webhook/...`                                                                    | PASS      |
| `go build ./...`                                                                          | PASS      |
| `! grep -q 'supportedEventTypes = map\[string\]bool' webhook/handler.go`                  | PASS (map removed) |
| `grep -q 'func knownEventTypes()' webhook/handler.go`                                     | PASS      |
| `grep -q 'EventMessageReceived' webhook/handler.go`                                       | PASS      |
| `grep -q 'EventMessageSent' webhook/handler.go`                                           | PASS      |
| `test -f webhook/filter_test.go`                                                          | PASS      |
| `test -f webhook/handler_event_types_test.go`                                             | PASS      |
| `grep -q 'bytePrefixMatch' webhook/filter_test.go`                                        | PASS      |
| `! grep -q 'bytePrefixMatch' webhook/webhook.go`                                          | PASS (helper stays in test file only) |
| `grep -rn 'go.mau.fi/whatsmeow' webhook/handler.go webhook/handler_event_types_test.go webhook/filter_test.go` | zero hits |

## Downstream Unblocks

- **04-03** (payload struct split + `Emit` wiring) now has a registration endpoint that accepts full `EventType` values like `"message.received"` / `"message.sent"`, plus a regression suite proving the filter path is dot-boundary correct.
- Phase 5 event-type expansions add new `EventType` constants to `events.go`; `knownEventTypes()` picks them up automatically — no handler edit needed.

## Self-Check: PASSED

- `webhook/filter_test.go` FOUND
- `webhook/handler.go` FOUND (modified — contains `knownEventTypes`, no `supportedEventTypes` map)
- `webhook/handler_event_types_test.go` FOUND
- Commit `0b2e2ef` FOUND in git log
- Commit `136e5ad` FOUND in git log
