---
phase: 04-webhook-taxonomy-cross-cutting-quality
plan: 04
subsystem: webhook
tags: [webhook, hmac, security, crypto, api]
requires: [04-01, 04-02, 04-03]
provides:
  - "SignPayload(body, secret, now) → Stripe-style X-WA-Signature header"
  - "VerifySignature(header, secret, body, maxAge) → nil|error"
  - "CreateWebhookResponse (with Secret) + WebhookResponse (no Secret) split"
  - "rotate_secret=true flow for explicit key rotation"
  - "docs/webhook-signing.md with Go / Node / Python consumer verifiers"
affects:
  - "All outgoing webhook deliveries: header name migrates from
    X-Webhook-Signature (plain hex) to X-WA-Signature (t=...,v1=...)"
  - "POST /api/webhooks response shape now includes `secret` exactly once"
  - "PUT /api/webhooks/:id {secret:''} now returns HTTP 400"
tech-stack:
  added: []
  patterns: ["Stripe-style signed webhook", "separate request/response types for secret lifecycle"]
key-files:
  created:
    - webhook/signature.go
    - webhook/signature_test.go
    - docs/webhook-signing.md
  modified:
    - webhook/delivery.go
    - webhook/handler.go
    - webhook/webhook_test.go
decisions:
  - "Separate CreateWebhookResponse (has Secret) vs WebhookResponse (no Secret) — not json:'-' — so it is structurally impossible to leak a secret through a GET handler."
  - "Empty-secret silent-clear is rejected at the handler layer; rotate_secret=true is the only explicit key-mutation path."
  - "Old X-Webhook-Signature header is removed outright (no transition window). Acceptable per RESEARCH A3 (zero-consumer prod assumption)."
metrics:
  tasks_completed: 2
  commits: 4
  completed: "2026-04-22"
---

# Phase 04 Plan 04: Webhook HMAC Rotation + Signed Delivery Summary

Introduce Stripe-style signed webhook deliveries (`X-WA-Signature:
t=<unix>,v1=<hex>`) via a new `webhook/signature.go`, migrate `delivery.go`
off the plain-hex `X-Webhook-Signature` header, split the create/response
types so GETs can never leak the signing secret, reject silent-clear `PUT
{"secret":""}` with HTTP 400, and ship consumer verifier examples in Go,
Node.js, and Python.

## Tasks executed

| # | Name | Commit |
|---|------|--------|
| 1 RED | Failing signature_test (SignPayload/VerifySignature undefined) | `d1a382c` |
| 1 GREEN | Implement signature.go with SignPayload + VerifySignature | `270f86b` |
| 2 RED | Failing secret-lifecycle + delivery-header tests | `f8540e1` |
| 2 GREEN | Wire delivery.go to SignPayload; split response structs; add rotate_secret; add docs/webhook-signing.md | `8e61daa` |

## Deltas

### Delivery (webhook/delivery.go)

```diff
- import crypto/hmac, crypto/sha256, encoding/hex
+ // (removed; signing now lives in signature.go)

- if webhook.Secret != "" {
-     signature := calculateSignature(jsonData, webhook.Secret)
-     req.Header.Set("X-Webhook-Signature", signature)
- }
+ if webhook.Secret != "" {
+     req.Header.Set("X-WA-Signature",
+         SignPayload(jsonData, webhook.Secret, time.Now()))
+ }

- func calculateSignature(payload []byte, secret string) string { ... }
```

### Handler (webhook/handler.go)

```diff
+ import crypto/rand, encoding/hex

+ type CreateWebhookResponse struct {
+     ID, URL, Secret string
+     EventTypes []string; Active bool; CreatedAt, UpdatedAt time.Time
+ }
+ func generateSecret() (string, error) { ... }    // 32B hex → 64 chars

  type UpdateWebhookRequest struct {
      URL, Secret *string
      EventTypes *[]string
      Active *bool
+     RotateSecret bool `json:"rotate_secret,omitempty"`
  }

  // CreateWebhook: if req.Secret == "" → generateSecret(); return
  // CreateWebhookResponse with Secret populated ONCE.

  // UpdateWebhook:
  //   RotateSecret=true  → generateSecret, persist, return CreateWebhookResponse
  //   Secret=""          → HTTP 400 `{"error":"to clear or rotate secret, set rotate_secret: true"}`
  //   Secret=<val>       → overwrite, return WebhookResponse (no Secret)
```

### Tests (webhook/webhook_test.go, webhook/signature_test.go)

New:
- `TestSignPayload_CanonicalHeaderFormat`
- `TestVerifySignature` (9 subtests: canonical, tampered body, tampered v1,
  stale ts, future ts, malformed header, missing v1, whitespace tolerant,
  non-numeric ts)
- `TestCreateWebhook_ReturnsSecretOnce`
- `TestUpdateWebhook_RejectsSilentClear`
- `TestUpdateWebhook_RotateSecret`
- `TestDelivery_EmitsXWASignatureHeader`
- `TestDelivery_DoesNotEmitLegacyHeader`

### docs/webhook-signing.md

New file with:
- Header format spec (`t=<unix>,v1=<hex>`, canonical input `<t>.<body>`).
- Secret lifecycle rules (return-once, rotation, silent-clear rejection).
- Three runnable consumer verifiers using `hmac.Equal` / `timingSafeEqual` /
  `hmac.compare_digest` respectively.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Cleanup] Removed dead `logWebhookSecretCleared` helper**
- **Found during:** Task 2 wiring
- **Issue:** The helper existed to surface the now-forbidden silent-clear
  behavior. After the rotate_secret guard lands it has no call sites and
  would trip an unused-function lint.
- **Fix:** Deleted the helper along with the old silent-clear branch.
- **Commit:** `8e61daa`

### No Other Deviations

The plan executed essentially as written; the deviation above is purely
housekeeping that follows from the plan's own guard.

## Backward-compat note

The plan-sanctioned `X-Webhook-Signature` → `X-WA-Signature` header rename
is a hard break: any consumer still verifying the legacy plain-hex header
will fail validation. This is acceptable under the `RESEARCH A3`
zero-consumer-prod assumption. Operators upgrading an existing fleet must
swap in the new verifier from `docs/webhook-signing.md` before deploying.

## Threat Model Check

All HIGH-severity threats mitigated:

- **T-04-04-01 / T-04-04-02** — HMAC-SHA-256 with `hmac.Equal` constant-time
  compare; per-webhook secret; 5-minute replay window documented.
- **T-04-04-03** — `GET` responses use a struct with no Secret field at all;
  the secret-carrying response is a different type (`CreateWebhookResponse`).
- **T-04-04-04** — silent clear blocked with HTTP 400.

## Verification Evidence

- `go build ./...` — clean.
- `go test -race ./...` — green across the repo.
- `grep -n "X-WA-Signature" webhook/delivery.go` → 1 hit.
- `grep -n "X-Webhook-Signature" webhook/delivery.go` → no hits (only in
  test file which asserts the legacy header is absent).
- `grep -n "calculateSignature" webhook/` → no hits.
- Acceptance-criteria greps from the plan all pass.

## Self-Check: PASSED

- `webhook/signature.go` — FOUND
- `webhook/signature_test.go` — FOUND
- `docs/webhook-signing.md` — FOUND
- commits `d1a382c`, `270f86b`, `f8540e1`, `8e61daa` — FOUND in `git log`
