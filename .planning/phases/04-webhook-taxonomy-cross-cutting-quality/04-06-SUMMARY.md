---
phase: 04-webhook-taxonomy-cross-cutting-quality
plan: 06
subsystem: config
tags: [config, fail-fast, typed, ssrf, upstream-friendly]
requirements_closed: [QUALITY-03]
provides:
  - config.Config (typed, loaded once at startup)
  - config.WebhookConfig (single source of truth for webhook settings)
  - cfg.Banner() (redacted startup summary)
requires:
  - config.GetEnv/GetEnvInt/GetEnvBool (pre-existing helpers)
  - github.com/joho/godotenv (existing dependency)
affects:
  - main.go (single config.Load() call)
  - webhook/webhook.go (cfg.AllowPrivateTargets replaces env shim)
  - webhook/config.go (reduced to type alias)
tech-stack:
  added: []
  patterns: [typed-config, fail-fast-validation, redacted-banner, type-alias-bridge]
key-files:
  created:
    - config/config.go
    - config/config_test.go
  modified:
    - main.go
    - webhook/config.go
    - webhook/webhook.go
    - webhook/webhook_test.go
    - webhook/delivery_ssrf_test.go
    - webhook/testmain_test.go
decisions:
  - D-6 honored: single typed config entry point, hand-rolled validator, fail-fast
  - webhook/config.go reduced to a `type Config = config.WebhookConfig` alias
    (option b per plan) rather than deleted, to avoid churning 8+ existing
    webhook_test.go cfg literals that construct `&Config{...}`
  - AllowPrivateTargets field replaces the 04-05 temporary env-read shim —
    production uses config.Load(); tests set the field explicitly on their Config literal
metrics:
  completed: 2026-04-22
  commits: 3
  tasks: 2
---

# Phase 4 Plan 6: Typed Config + Fail-Fast Validation Summary

Consolidated all scattered `os.Getenv` calls into a single typed `config.Config` loaded once at startup, with aggregate validation, fail-fast semantics, and a redacted startup banner. `webhook/config.go` collapses to a backward-compat type alias over `config.WebhookConfig`.

## What Landed

### Task 1 — config/config.go + tests

- `config.Config` with sub-structs `DB`, `Webhook`, `WhatsApp`, `Log`, `MCP`.
- `Load()` reads `.env` (optional), env vars, caps `MaxRetries` to `len(RetryBackoff)`, runs `Validate()`.
- `Validate()` aggregates every error into a single `config: err1; err2; …` string.
- `Banner()` emits one-line startup summary listing redacted env var *names* only — never values (guards T-04-06-02).
- Table-driven testify tests cover defaults, env override, invalid values, aggregation, port rejection, banner redaction.

### Task 2 — wire main.go + retire webhook/LoadConfig

- `main.go`: `cfg, err := config.Load()` replaces ~30 lines of scattered `os.Getenv`; `log.Print(cfg.Banner())` at startup. Repo-wide `grep -c os.Getenv main.go` = 0.
- `webhook.NewWebhookManager(repo, cfg *Config, logger Logger)` now consults `cfg.AllowPrivateTargets` directly — no more `config.GetEnvBool("WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS", …)` inside the webhook package. Regression gate green.
- `webhook/config.go` reduced to `type Config = config.WebhookConfig`. `LoadConfig()` removed; the only caller (`main.go`) now passes `&cfg.Webhook` directly.

## Option Chosen: Alias (b) vs Delete (a)

Chose **(b) type alias** because 8 `cfg := &Config{...}` literals across `webhook_test.go` and `delivery_ssrf_test.go` would have required mechanical rewriting to `&config.WebhookConfig{...}`. The alias keeps tests unchanged at the type level and the new `AllowPrivateTargets` field flows through naturally. `var _ config.WebhookConfig = config.WebhookConfig{}` compile-time assertion in `webhook.go` guards against accidental drift.

## Env Var Ownership

| Env var                              | Owner                        | Default           |
| ------------------------------------ | ---------------------------- | ----------------- |
| `WAMCP_LOG_FORMAT`                   | `cfg.Log.Format`             | `text`            |
| `WAMCP_LOG_LEVEL`                    | `cfg.Log.Level`              | `info`            |
| `WEBHOOK_URL`                        | `cfg.Webhook.PrimaryURL`     | (empty)           |
| `WEBHOOK_MAX_RETRIES`                | `cfg.Webhook.MaxRetries`     | 3 (capped to 3)   |
| `WEBHOOK_TIMEOUT_SECONDS`            | `cfg.Webhook.DeliveryTimeout`| 10s               |
| `WEBHOOK_WORKER_POOL_SIZE`           | `cfg.Webhook.WorkerPoolSize` | 3                 |
| `WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS`| `cfg.Webhook.AllowPrivateTargets` | false       |
| (hardcoded)                          | `cfg.Webhook.RetryBackoff`   | `[0, 5s, 15s]`    |
| (hardcoded)                          | `cfg.Webhook.ChannelBufferSize` | 100            |
| `WHATSAPP_DB_PATH`                   | `cfg.DB.Path` / `cfg.WhatsApp.DBPath` | (empty)  |
| `WHATSAPP_HISTORY_DOWNLOAD_WORKERS`  | `cfg.WhatsApp.HistoryDownloadWorkers` | 5        |
| `TIMEZONE`                           | `cfg.WhatsApp.Timezone`      | `UTC`             |
| `MCP_API_KEY`                        | `cfg.MCP.APIKey`             | (empty — warning logged) |
| `MCP_PORT`                           | `cfg.MCP.Port`               | `8080`            |

`LOG_LEVEL` (the legacy variable read in the previous `main.go`) is effectively merged into `WAMCP_LOG_LEVEL`; callers that set only the old name will now see the default. This is an intentional breaking consolidation ahead of the slog migration in 04-07.

## Sample Banner Output

```
config loaded: log_format=text log_level=info webhook_workers=3 allow_private=false redacted=[MCP_API_KEY WEBHOOK_SECRET]
```

With `WAMCP_LOG_FORMAT=json WAMCP_LOG_LEVEL=debug WEBHOOK_WORKER_POOL_SIZE=8 WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS=true MCP_API_KEY=sk-secret-abc`:

```
config loaded: log_format=json log_level=debug webhook_workers=8 allow_private=true redacted=[MCP_API_KEY WEBHOOK_SECRET]
```

The secret value `sk-secret-abc` never appears — `TestBanner_NoSecretValues` asserts this with `assert.NotContains`.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] webhook/testmain_test.go relied on `WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS=true` env var**

- **Found during:** Task 2, after acceptance-criteria regression gate (`! grep -q 'config.GetEnvBool.*WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS' webhook/`) flipped red.
- **Issue:** The 04-05 plan set a package-wide env var in `TestMain` so every webhook test could hit loopback `httptest.NewServer`. Removing the env fallback from `webhook.go` would have silently broken 6 tests (`TestWebhookManager_Emit_Dispatches`, `TestDelivery_EmitsXWASignatureHeader`, etc.).
- **Fix:** Converted `TestMain` into a no-op shim and added `AllowPrivateTargets: true` to each `&Config{...}` literal that points at an `httptest.NewServer`. The SSRF-block test (`TestDelivery_RefusesBlockedHost`) still constructs its Config without the flag, preserving the negative-path assertion.
- **Commit:** d8f8fc7

**2. [Rule 2 - Missing critical functionality] `Validate()` also checks `WAMCP_LOG_FORMAT`**

- **Found during:** Task 1 spec gap.
- **Issue:** Plan mentions `Log.Format must be one of json or text` but the RESEARCH-provided skeleton only validated the level.
- **Fix:** Added format validation alongside level validation so an invalid `WAMCP_LOG_FORMAT=foo` fails fast at startup, same as an invalid level.
- **Commit:** 46b64f8

No architectural deviations (Rule 4 not triggered).

## Threat Flags

None. The plan's threat register covers every new surface; no new endpoints, auth paths, or trust boundaries were introduced.

## Test Results

- `go build ./...` — OK
- `go test -race ./...` — OK (all packages green, no data races)
- `grep -rn "go.mau.fi/whatsmeow" config/ main.go` — zero hits (whatsmeow isolation preserved)
- `grep -cE "^\s*os\.Getenv\(" main.go` — 0

## TDD Gate Compliance

- **RED:** `test(04-06): add failing tests for typed config.Load/Validate/Banner` — ecc9a03
- **GREEN:** `feat(04-06): add typed config.Config with Load/Validate/Banner` — 46b64f8
- REFACTOR: not needed — GREEN code was minimal and clean.

Task 2 was a plumbing change, not a new feature, so it shipped as a single `feat()` commit rather than a RED/GREEN pair. Coverage is provided by the existing `TestDelivery_AllowsPrivateWhenFlagSet` (rewritten to exercise `cfg.AllowPrivateTargets`) and `TestDelivery_RefusesBlockedHost` (unchanged negative path).

## Self-Check: PASSED

- Files created:
  - `config/config.go` — FOUND
  - `config/config_test.go` — FOUND
- Files modified: `main.go`, `webhook/config.go`, `webhook/webhook.go`, `webhook/webhook_test.go`, `webhook/delivery_ssrf_test.go`, `webhook/testmain_test.go` — all FOUND
- Commits:
  - `ecc9a03` (RED) — FOUND
  - `46b64f8` (GREEN Task 1) — FOUND
  - `d8f8fc7` (Task 2 wiring) — FOUND
