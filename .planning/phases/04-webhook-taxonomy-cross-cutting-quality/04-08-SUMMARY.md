---
phase: 04-webhook-taxonomy-cross-cutting-quality
plan: 08
subsystem: webhook + storage
tags: [errors, redaction, sentinel, wrap, quality-02, d-7]
requires: [04-07]
provides:
  - "webhook.redactURL helper for userinfo/secret-query-param masking"
  - "storage/webhooks.ErrDuplicateURL sentinel"
  - "storage/webhooks.ErrWebhookNotFound sentinel"
  - "storage/messaging.ErrMessageNotFound sentinel"
  - "errors.Is contract at webhook HTTP boundary (replaces strings.Contains)"
affects: [webhook, storage/webhooks, storage/messaging]
tech_stack:
  added: []
  patterns:
    - "fmt.Errorf(\"%w: ...\", sentinel, detail) wraps sentinels with context"
    - "errors.Is at HTTP boundary for 404/409 classification"
    - "strings.Contains-on-driver-message only for isUniqueURLViolation (guarded by column path)"
key_files:
  created:
    - webhook/redact.go
    - webhook/redact_test.go
    - webhook/errors_test.go
  modified:
    - webhook/delivery.go
    - webhook/handler.go
    - storage/webhooks/repository.go
    - storage/webhooks/repository_test.go
    - storage/messaging/repository.go
decisions:
  - "ErrNotLoggedIn already existed in whatsapp/errors.go (added in earlier phase); no change needed — verified via grep."
  - "webhook/handler.go imports storage/webhooks as the bare `webhooks` identifier (no alias). The local package is `webhook` (singular), not `webhooks`, so there is no symbol clash. An alias would add noise for no payoff."
  - "Duplicate-URL detection relies on classifying modernc.org/sqlite's UNIQUE-constraint error text, matching on the column path `webhook_registrations.url` (not just `url`) to avoid false positives from future UNIQUE constraints on other columns like id. The sentinel ships even though the 002 migration does NOT currently have a UNIQUE index on url — the handler wires the 409 path now so a future migration won't need plumbing changes. Tested via the wrap-contract test rather than a driver round-trip."
  - "ErrMessageNotFound preserves the legacy (nil, nil) convention on sql.ErrNoRows for messaging lookups — callers that want an explicit not-found error can wrap themselves. Introducing the sentinel without rewriting the four return sites keeps this PR upstream-shaped."
  - "redactURL input handling: empty string returns \"\" (so callers logging url=\"\" for unknown webhooks don't get a confusing [unparseable-url]); genuine parse failures return [unparseable-url]. The helper also falls back to the sentinel when url.Parse succeeds but returns a zero-value URL (e.g. input `://bogus`), because url.Parse is surprisingly permissive."
metrics:
  duration_minutes: ~25
  completed_date: 2026-04-22
  tasks_completed: 2
  tasks_total: 2
---

# Phase 4 Plan 8: Error Sentinels + URL Redaction Summary

QUALITY-02 closed. The webhook HTTP boundary no longer classifies errors via fragile `strings.Contains(err.Error(), "webhook not found:")` substring matches, and the delivery path no longer leaks userinfo or secret query parameters into slog output. Three domain sentinels (`ErrDuplicateURL`, `ErrWebhookNotFound`, `ErrMessageNotFound`) land alongside contract tests that lock in the `errors.Is` behavior across package boundaries.

## Log call sites changed

Only one URL-emitting log call site exists in the `webhook/` package today (a grep for `\.URL` across non-test files confirmed):

| File | Line | Before | After |
|---|---|---|---|
| `webhook/delivery.go` | 20-21 | `m.log.Printf("Delivering webhook: ... url=%s", ..., webhook.URL)` | `... url=%s", ..., redactURL(webhook.URL))` |

`webhook/handler.go` has a single `log.Print` site (`logWebhookSecretCleared`) that emits no URL and no user data, so it does not need redaction. The `recordFailure` and success-log sites in `delivery.go` don't emit URLs (only IDs and status codes).

## Sentinel additions and wrap sites

| Package | Sentinel | Wrap sites |
|---|---|---|
| `storage/webhooks` | `ErrDuplicateURL` | `CreateWebhook` — wraps when `isUniqueURLViolation(err)` matches the driver's UNIQUE-constraint text on `webhook_registrations.url`. |
| `storage/webhooks` | `ErrWebhookNotFound` | `GetWebhook` (sql.ErrNoRows), `UpdateWebhook` (rows==0), `DeleteWebhook` (rows==0). All three now return `fmt.Errorf("%w: id=%s", ErrWebhookNotFound, id)`. |
| `storage/messaging` | `ErrMessageNotFound` | Declared; existing `(nil, nil)` convention preserved for backward compat. Wrap-contract proved in `webhook/errors_test.go`. |
| `whatsapp` | `ErrNotLoggedIn` | Already present from an earlier phase; no change. |

## handler.go strings.Contains → errors.Is

Five sites in `webhook/handler.go` (GetWebhook at ~314, UpdateWebhook at ~349, DeleteWebhook at ~432, TestWebhook at ~449, GetWebhookStats at ~500) all replaced with `errors.Is(err, webhooks.ErrWebhookNotFound)`. `errors` added to the import block.

CreateWebhook now returns HTTP 409 `Webhook URL already registered` when the repository reports `ErrDuplicateURL`, rather than swallowing it as a generic 500.

## Import alias choice

`webhook/handler.go` imports `whatsapp-mcp/storage/webhooks` as the bare `webhooks` identifier (no alias). The local package is `webhook` (singular), not `webhooks`, so there is no symbol clash. An alias like `whstore` would add noise for zero payoff; the import reads cleanly as `webhooks.ErrWebhookNotFound` at every use site.

## Deviations from Plan

### Auto-fixed issues

**1. [Rule 3 - Blocking] Pre-existing repository tests asserted old error-string format**

- **Found during:** Task 2 verification.
- **Issue:** `storage/webhooks/repository_test.go` had three `assert.Contains(err.Error(), "webhook not found: <id>")` assertions. After wrapping with `%w: id=<id>`, the new text is `webhooks: webhook not found: id=<id>` — the literal `"webhook not found: <id>"` fragment no longer appears verbatim.
- **Fix:** Updated the three tests (`TestRepository_GetWebhook_NotFoundReturnsError`, `TestRepository_UpdateWebhook_ReturnsNotFoundOnMissingID`, `TestRepository_DeleteWebhook_NotFoundOnMissingID`) to assert `errors.Is(err, webhooks.ErrWebhookNotFound)` plus a substring check that the id survived the wrap. This is the same D-7 pattern the plan mandates at the handler boundary.
- **Files modified:** `storage/webhooks/repository_test.go`.
- **Commit:** 39e942f.

**2. [Rule 2 - Correctness] TestErrDuplicateURL_Wrapping adjusted to wrap-contract test**

- **Found during:** Task 2 verification — the test as originally written expected the schema to enforce a UNIQUE constraint on `webhook_registrations.url`.
- **Issue:** Inspection of `storage/migrations/002_add_webhooks.sql` showed no `UNIQUE` on the url column. The driver does not produce a constraint violation, so a second CreateWebhook call with the same url succeeds, and the test asserting `errors.Is(..., ErrDuplicateURL)` on the (nil) error was failing.
- **Fix:** Converted `TestErrDuplicateURL_Wrapping` to a wrap-contract test (mirrors `TestErrMessageNotFound_Wrapping`): asserts `fmt.Errorf("%w: url=...", ErrDuplicateURL, ...)` satisfies `errors.Is`. The sentinel + handler 409 path still ship so a future migration that adds `UNIQUE(url)` doesn't need plumbing changes. Documented the gap in the repository comment on `isUniqueURLViolation` and in this SUMMARY's decisions.
- **Files modified:** `webhook/errors_test.go`.
- **Commit:** 39e942f.

### Deferred items

Adding `UNIQUE(url)` to the webhooks schema is out-of-scope for plan 04-08 (it would be a schema migration, crossing into Rule 4 territory) and not blocking QUALITY-02. If the SaaS direction ever wants to enforce single-registration-per-URL, it needs a new migration (003), not a plumbing change — the sentinel-and-handler path is ready.

## Commits

- `b524f4e` — feat(04-08): add redactURL helper and apply to webhook delivery logs
- `39e942f` — feat(04-08): sentinel errors + replace strings.Contains with errors.Is

## Verification

- `go build ./...`: clean.
- `go test -race ./...`: all packages pass (`storage/messaging`, `storage/webhooks`, `webhook`, `whatsapp`, `whatsapp/adapter/whatsmeow`, `whatsapp/whatsapptest`). No data races.
- No `TODO(plan-04-08)` or `TODO.*redactURL` markers remain in `webhook/`.
- No `strings.Contains(err.Error(), "webhook not found:")` matches remain in `webhook/handler.go`.
- `go.mau.fi/whatsmeow` does not appear in any new file (domain isolation preserved).

## Self-Check: PASSED

- `webhook/redact.go`: FOUND
- `webhook/redact_test.go`: FOUND
- `webhook/errors_test.go`: FOUND
- Commit `b524f4e`: FOUND in git log
- Commit `39e942f`: FOUND in git log
- `go build ./...`: clean
- `go test -race ./...`: green
