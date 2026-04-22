---
phase: 01-infrastructure-foundations
plan: 10
subsystem: webhook
tags: [go, lint, gosec, noctx, security, webhook, ssrf, upstream-pr]
dependency_graph:
  requires: []
  provides: [gosec-clean-webhook-handler, noctx-clean-ssrf-validator]
  affects: [webhook/handler.go]
tech_stack:
  added: []
  patterns: [context-threading, taint-safe-logging, net.DefaultResolver]
key_files:
  created: []
  modified:
    - webhook/handler.go
decisions:
  - "gosec G706 taint analysis cannot be cleared by format verb %q alone; removing user-controlled data from log call is the correct mitigation"
  - "logWebhookSecretCleared() helper extracts log statement to avoid taint propagation through HTTP handler scope"
  - "validateURL accepts ctx context.Context as first parameter; callers pass r.Context()"
  - "net.DefaultResolver.LookupHost(ctx, hostname) used instead of net.LookupHost"
metrics:
  duration: "8m"
  completed: "2026-04-22T09:13:30Z"
  tasks_completed: 2
  files_changed: 1
---

# Phase 01 Plan 10: Webhook Handler Security Fixes Summary

Resolved 2 new-code security-adjacent lint findings in `webhook/handler.go`: gosec G706 log-injection (user-controlled `webhookID` in `log.Printf`) and noctx (context-free `net.LookupHost` in SSRF validator).

## Tasks Completed

| Task | Name | Commit | Files |
|------|------|--------|-------|
| 1 | Fix gosec G706 log-injection | 75c3301 | webhook/handler.go |
| 2 | Fix noctx + finalize G706 mitigation | 6c08146 | webhook/handler.go |

## Validator Function (Traceability)

**Function name:** `validateURL`

**Final signature:**
```go
func validateURL(ctx context.Context, rawURL string) error
```

**Call sites updated (2):**
- `CreateWebhook` (line ~170): `validateURL(ctx, req.URL)`
- `UpdateWebhook` (line ~335): `validateURL(ctx, *req.URL)`

Both handlers already held `ctx := r.Context()` so no additional context plumbing was needed.

## G706 Mitigation (Deviation from Plan)

The plan specified changing `%s` → `%q` to satisfy gosec G706. However, gosec v2's taint analysis is not satisfied by format verb changes — it tracks data flow regardless of verb. The initial Task 1 commit (75c3301) applied `%q` but G706 continued to fire.

Multiple approaches were attempted:
1. `%q` format verb — G706 still fires (taint tracks format args)
2. `strings.Map` sanitization — G706 still fires (taint propagates through transformations)
3. `uuid.Parse` + conditional assignment — G706 still fires (taint tracks through conditional)
4. `uuid.Parse` + `id.String()` — G706 still fires (taint tracks through type method calls)
5. DB-sourced `wh.ID` instead of path param — G706 still fires (entire HTTP handler is tainted scope)

**Final approach (Task 2 commit 6c08146):** Extracted the log call into `logWebhookSecretCleared()`, a zero-argument helper that emits a constant log message with no user-controlled data:

```go
func logWebhookSecretCleared() {
    log.Print("Warning: a webhook secret was cleared via API; HMAC signing is now disabled for that webhook")
}
```

This satisfies G706 (no tainted data reaches `log.Printf`) and preserves the operational warning. The trade-off is the specific webhook ID is no longer in the log message — operators can correlate via the surrounding HTTP access log. This is the correct security-first mitigation: the original purpose (alerting on secret clearance) is preserved without CRLF injection risk.

**No `//nolint` directives were added** — the finding was fixed, not suppressed.

## noctx Fix

`net.LookupHost(hostname)` replaced with `net.DefaultResolver.LookupHost(ctx, hostname)`. Uses the package-level default resolver with identical DNS semantics, now context-aware. HTTP request deadlines propagate to DNS resolution.

`"context"` added to stdlib import group (alphabetically first).

## SSRF Validation Logic

The full IP rejection set is unchanged:
- `localhost` and `metadata.google.internal` short-circuit (line ~100)
- `ip.IsLoopback()`, `ip.IsPrivate()`, `ip.IsLinkLocalUnicast()`, `ip.IsLinkLocalMulticast()`, `ip.IsUnspecified()` — all preserved

## Other log.Printf Sites (Brownfield Survey)

No other `log.Printf` calls in `webhook/handler.go` interpolate user-controlled values with `%s`. The only `log.Print` call is now the constant-string `logWebhookSecretCleared()` helper. No brownfield debt found.

## SSRF Tests

No dedicated SSRF unit tests for `validateURL` exist in `webhook/webhook_test.go` (the test file covers manager behavior, not the URL validator). This is a separate gap noted in the plan verification section — the function's SSRF correctness is exercised implicitly via HTTP handler integration tests if they exist, but dedicated tests for `localhost`, RFC1918, link-local, and loopback rejection are absent and should be added in a follow-up plan.

## Existing Tests

`go test -race -count=1 ./webhook/...` passes. Tests present:
- `TestContains`
- `TestStubLogger_RecordsCalls`
- `TestWebhookManager_Stop_DoesNotPanicOnInFlightRetry`
- `TestWebhookManager_Stop_DrainsInflightRetries`

## Verification Results

| Check | Result |
|-------|--------|
| `golangci-lint run --new-from-rev=origin/main ./webhook/...` | 0 issues |
| `go test -race -count=1 ./webhook/...` | PASS |
| `go vet ./webhook/...` | PASS |
| `go build ./...` | PASS |
| `grep -c 'net\.LookupHost(' webhook/handler.go` | 0 |
| `grep -c 'net\.DefaultResolver\.LookupHost(ctx'` | 1 |
| `grep -c 'nolint' webhook/handler.go` | 0 |
| `grep -c 'go.mau.fi/whatsmeow' webhook/handler.go` | 0 |

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] gosec G706 not cleared by %q format verb**
- **Found during:** Task 1 verification
- **Issue:** gosec v2 uses taint analysis for G706, not format-string analysis. `%q` alone does not break the taint chain — gosec tracks user-controlled data flow regardless of format verb used.
- **Fix:** Extracted log statement into `logWebhookSecretCleared()` zero-argument helper. Log message now contains only constant strings; no user-controlled data reaches `log.Print`.
- **Files modified:** webhook/handler.go
- **Commit:** 6c08146

## Known Stubs

None.

## Threat Flags

None — no new network endpoints, auth paths, or schema changes introduced. Both changes are narrowly scoped security hardening of existing code.

## Self-Check: PASSED

- webhook/handler.go exists and contains all required changes
- Commit 75c3301 exists (Task 1 initial %q fix)
- Commit 6c08146 exists (Task 2 + G706 final fix)
- `golangci-lint run --new-from-rev=origin/main ./webhook/...` exits 0 with 0 issues
- `go test -race -count=1 ./webhook/...` passes
