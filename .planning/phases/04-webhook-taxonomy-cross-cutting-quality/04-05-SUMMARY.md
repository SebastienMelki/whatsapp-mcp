---
phase: 04-webhook-taxonomy-cross-cutting-quality
plan: 05
subsystem: webhook
tags: [webhook, ssrf, security, http, dns-rebinding]
requires: [04-03]
provides:
  - "newSafeHTTPClient(timeout, allowPrivate, resolver) — resolve-once-dial-IP SSRF guard"
  - "ipResolver function type injected by constructor (no package-var mutation)"
  - "isBlockedIP(net.IP) — loopback/RFC1918/ULA/link-local/CGNAT/metadata blocklist"
  - "WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS escape hatch with WARN log at startup"
  - "newWebhookManagerWithResolver test seam for -race safe stubbing"
affects:
  - webhook/webhook.go (NewWebhookManager now wires custom Transport)
  - existing webhook tests relying on httptest.NewServer loopback delivery
tech-stack:
  added: []
  patterns:
    - "Constructor-injected resolver (function value) instead of package-level var"
    - "Resolve-once-dial-IP: defeats DNS rebinding by validating every IP in the resolved set and then dialing the validated IP directly"
    - "TLS SNI preserved (req.URL.Host untouched) — Pitfall 3 compliance"
key-files:
  created:
    - webhook/transport.go
    - webhook/transport_test.go
    - webhook/delivery_ssrf_test.go
    - webhook/testmain_test.go
  modified:
    - webhook/webhook.go
decisions:
  - "Resolver injection via constructor parameter over package-level var: eliminates -race hazard and t.Cleanup ordering issues flagged in prior design"
  - "TestMain in webhook package enables WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS for package-wide defaults so pre-existing httptest.NewServer (loopback) tests keep working without touching webhook_test.go (owned by parallel plan 04-04)"
  - "Registration-time validateURL in handler.go left untouched — belt-and-suspenders with new delivery-time layer"
metrics:
  duration: "~25 min"
  completed: 2026-04-22
requirements: [WEBHOOK-06, QUALITY-05]
---

# Phase 04 Plan 05: Delivery-time SSRF Guard Summary

Delivery-time SSRF blocklist with resolve-once-dial-IP DNS-rebinding defense
for the webhook HTTP client, using a constructor-injected resolver to keep
`-race` clean and avoid `t.Cleanup` ordering hazards.

## What Shipped

- **`webhook/transport.go`** — `ipResolver` type, `newSafeHTTPClient(timeout,
  allowPrivate, resolver)`, and `isBlockedIP(net.IP)`. The custom
  `Transport.DialContext` resolves the hostname **once**, validates every
  returned IP against `isBlockedIP`, and then dials the validated IP
  directly. Because validation and dial operate on the same resolved set,
  DNS rebinding cannot flip the validated hostname to an internal IP
  between steps. When `resolver` is nil, `net.DefaultResolver.LookupIP` is
  used — no package-level state is mutated.

- **Blocklist coverage** — loopback (`ip.IsLoopback`), RFC1918 + IPv6 ULA
  (`ip.IsPrivate`), link-local (`IsLinkLocalUnicast` + `IsLinkLocalMulticast`),
  unspecified (`IsUnspecified`), CGNAT 100.64.0.0/10 (explicit range check
  because `IsPrivate` excludes it), and cloud metadata endpoints
  (`169.254.169.254`, `fd00:ec2::254`).

- **`webhook/webhook.go`** — `NewWebhookManager` now delegates to
  `newWebhookManagerWithResolver(repo, cfg, logger, allowPrivate, nil)`. The
  `allowPrivate` flag is sourced from `WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS`
  via `config.GetEnvBool`; when true, a `WARN:` line is emitted via the
  supplied `Logger` at construction time.

- **`webhook/transport_test.go`** — table-driven `TestIsBlockedIP` covers
  every blocklist bullet plus public-IP negatives. `TestNewSafeHTTPClient_*`
  suite proves rebinding rejection, mixed-IP rejection, metadata rejection,
  `allowPrivate=true` bypass, and `nil` resolver wiring.

- **`webhook/delivery_ssrf_test.go`** — e2e tests via the
  `newWebhookManagerWithResolver` seam: one asserts delivery fails with
  `refusing to dial` when the resolver returns `10.0.0.1` for a
  public-looking URL AND that the sentinel `httptest.NewServer` never sees
  the request. The second asserts loopback delivery succeeds when
  `WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS=true` AND that the WARN log is
  emitted at startup.

- **`webhook/testmain_test.go`** — `TestMain` sets
  `WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS=true` for the webhook package so
  pre-existing tests in `webhook_test.go` (owned by parallel plan 04-04)
  continue to deliver to their `httptest.NewServer` (loopback-only)
  endpoints without needing modification. SSRF-assertion tests bypass this
  default either by calling `newWebhookManagerWithResolver` with
  `allowPrivate=false` directly (Task 2 test) or by construction via
  `newSafeHTTPClient(..., false, stub)` (Task 1 tests).

## Why This Design

- **Constructor-injected resolver over package-var monkey-patch.** The
  earlier draft used `var defaultIPResolver ipResolver` with `t.Cleanup`
  restoration. `go test -race` can flag this pattern when parallel tests
  swap the var concurrently; `t.Cleanup` ordering is also brittle when
  goroutines outlive the test function. Passing the resolver as a
  parameter to `newSafeHTTPClient` and to `newWebhookManagerWithResolver`
  makes the dependency explicit, keeps the production default (`nil` →
  `net.DefaultResolver`) in one place, and eliminates the race surface.

- **`req.URL.Host` untouched (Pitfall 3 compliance).** The DialContext
  receives the dial address separately from the request URL used by the
  TLS handshake. By connecting to the validated IP at the transport layer
  while leaving `req.URL.Host` alone, TLS SNI and certificate validation
  continue to work against the original hostname.

- **TestMain package-wide default.** Because success criteria forbid any
  change to `webhook/webhook_test.go`, a `TestMain` that opts the whole
  package into allow-private at test time is the least invasive way to
  keep those loopback tests green while still exercising the real
  blocklist in dedicated assertion tests.

## Scope Notes

- **Registration-time `validateURL` in `webhook/handler.go` NOT changed.**
  This plan adds the delivery-time belt-and-suspenders layer; the
  registration-time check stays as the first defense.

- **WARN log is a stub for slog migration.** Plan 04-07 migrates webhook
  logging to structured `slog`. Until then the WARN line is a plain
  `Logger.Printf` with a `WARN:` prefix so `grep` assertions can verify
  it is emitted.

- **Direct `config.GetEnvBool` read in `webhook.go` is temporary.** Plan
  04-06 Task 2 moves the flag under `config.Config.Webhook.AllowPrivateTargets`
  and includes a regression grep asserting this direct read is gone by end
  of Wave 5.

## Deviations from Plan

**None.** The plan specified constructor-injection, the test seam, the
TestMain-based default for pre-existing tests was also the natural
interpretation of the "do not touch webhook_test.go" constraint in success
criteria. All acceptance criteria green.

## Verification

```
$ go build ./...                               # clean
$ go test -race ./webhook/... -v 2>&1 | tail
ok    whatsapp-mcp/webhook    3.971s
$ go test -race ./... 2>&1 | tail
ok    whatsapp-mcp/storage/messaging   4.938s
ok    whatsapp-mcp/storage/webhooks    3.692s
ok    whatsapp-mcp/webhook             (cached)
ok    whatsapp-mcp/whatsapp            4.600s
```

Grep acceptance criteria (from plan):

- `grep -q "func newSafeHTTPClient(timeout time.Duration, allowPrivate bool, resolver ipResolver) *http.Client" webhook/transport.go` — ok
- `! grep -rq "defaultIPResolver" webhook/` — ok (no package-var resolver)
- `! grep -q "req.URL.Host =" webhook/transport.go` — ok (TLS SNI preserved)
- `grep -q "refusing to dial" webhook/transport.go` — ok
- `! grep -qE "Transport: &http.Transport\{" webhook/webhook.go` — ok (inline construction removed)
- `grep -rq "go.mau.fi/whatsmeow" webhook/` — returns zero lines (domain boundary intact)

## Commits

- `7f7ba5f` test(04-05): add failing SSRF transport tests
- `ce6d7e0` feat(04-05): add newSafeHTTPClient with resolve-once-dial-IP SSRF guard
- `23b6274` test(04-05): add failing e2e SSRF delivery tests
- `29cad1f` feat(04-05): wire newSafeHTTPClient into NewWebhookManager + SSRF e2e tests

## Self-Check: PASSED

- webhook/transport.go — FOUND
- webhook/transport_test.go — FOUND
- webhook/delivery_ssrf_test.go — FOUND
- webhook/testmain_test.go — FOUND
- Commit 7f7ba5f — FOUND
- Commit ce6d7e0 — FOUND
- Commit 23b6274 — FOUND
- Commit 29cad1f — FOUND
- `go build ./...` — clean
- `go test -race ./webhook/...` — PASS
- No changes to webhook/signature.go, webhook/handler.go, webhook/webhook_test.go, docs/webhook-signing.md
