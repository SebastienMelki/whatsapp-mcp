# Integration Suite

The `integration/` module is the real-WhatsApp test suite for whatsapp-mcp. It
exercises the full binary stack (whatsmeow adapter → SQLite → webhook manager
→ MCP server) against a logged-in WhatsApp account you control, asserting
both outgoing behavior (send) and incoming behavior (webhooks, MCP tool calls).

The suite is **manual-only**: every run costs API time on your test account,
the random jitter between sends is a hard floor (500ms + up to 250ms), and a
hard per-run send cap (default 200) stops the suite from hammering WhatsApp
if a test loops. CI does not run these tests; you run them locally before
cutting a release.

## Prerequisites

- A logged-in session on the main binary (`./whatsapp-mcp` has scanned its QR
  and persisted the whatsmeow session DB under `data/whatsapp_auth.db`).
- A **second** WhatsApp account (second phone number, second device) — its
  JID goes in `WAMCP_INTEG_SECOND_JID`. Per D-05 we do not ship a shared
  fixture account; each developer brings their own pair.
- Go 1.25.5+. The `integration/` module is linked via `go.work` at the repo
  root, so a plain `go test -tags integration ./integration/...` from the
  repo root resolves correctly.

## One-time setup (bootstrap)

Run the bootstrap CLI once after logging in the main binary. It sends a seed
message to the second JID and writes `integration/.fixtures.json` (gitignored).

```bash
export WAMCP_INTEG_SECOND_JID=5511888888888@s.whatsapp.net
go run -tags integration ./integration/cmd/bootstrap seed
```

You will be prompted at stdin for:

- A **test group JID** — create a WhatsApp group named `WAMCP Integration Test
  Group` that includes both the primary account and the second number, then
  paste the resulting group JID (looks like `12036...@g.us`).
- A **test label ID** — create a label named `WAMCP_TEST` in WhatsApp and
  paste its label ID.

Bootstrap is idempotent: re-running `seed` with a valid `.fixtures.json`
prints `fixtures still valid ... no-op` and exits 0. Use `reset` to force a
re-seed, or `status` to print the current fixtures.

```bash
go run -tags integration ./integration/cmd/bootstrap status
go run -tags integration ./integration/cmd/bootstrap reset
```

## Environment variables

| Name                         | Required | Default                        | Purpose                                                                 |
|------------------------------|----------|--------------------------------|-------------------------------------------------------------------------|
| `WAMCP_INTEG_SECOND_JID`     | yes      | —                              | JID of the second WhatsApp account (recipient for send-and-observe).    |
| `WAMCP_INTEG_SEND_CAP`       | no       | `200`                          | Hard ceiling on total sends per `go test` invocation (D-03 #1).         |
| `WAMCP_INTEG_QUIET_MIN_SEC`  | no       | `30`                           | Lower bound on the random quiet period between test clusters (D-03 #4). |
| `WAMCP_INTEG_QUIET_MAX_SEC`  | no       | `60`                           | Upper bound on the random quiet period.                                 |
| `WAMCP_INTEG_FIXTURES_PATH`  | no       | `integration/.fixtures.json`   | Override the fixtures file path.                                        |
| `WAMCP_INTEG_ALLOW_RESTART`  | no       | `false`                        | Escape hatch for the run-lock (see Troubleshooting).                    |
| `WAMCP_INTEG_DATA_DIR`       | no       | `t.TempDir()` (hermetic)       | Persistent session-DB dir shared between bootstrap + suite runs.        |

Leaving `WAMCP_INTEG_SECOND_JID` unset is the expected state on unprivileged
machines: `RequireWhatsApp(t)` calls `t.Skip(...)` and the suite passes
silently.

## Running the suite

Full suite:

```bash
go test -tags integration ./integration/...
```

Single category (e.g. round-trip only):

```bash
go test -tags integration -run TestRoundTrip ./integration/...
```

Regenerate goldens after a legitimate payload-shape change (audit the diff
before committing):

```bash
go test -tags integration -update ./integration/...
```

Harness unit tests (SendBudget / CircuitBreaker / RunLock / Jitter /
Normalize) are tag-free and run under the default test invocation:

```bash
go test ./integration/harness/...
```

## Ban defenses

The suite enforces four layers of ban-risk mitigation (D-03):

1. **Send budget** — a per-process atomic counter with a hard cap
   (`WAMCP_INTEG_SEND_CAP`, default 200). Exceeding it returns an error from
   `rig.SendText` and aborts the test.
2. **Circuit breaker** — the webhook receiver trips a breaker on
   `connection.temp_banned`, `connection.logged_out`, or
   `connection.connect_failure` deliveries. Once tripped, further sends fail
   fast.
3. **Run-lock** — a filesystem marker at `integration/.runlock` prevents
   back-to-back runs from restart loops. A stale marker blocks the next run
   until you clear it (override with `WAMCP_INTEG_ALLOW_RESTART=true`).
4. **Quiet period + jitter** — between test clusters the suite sleeps
   `WAMCP_INTEG_QUIET_MIN_SEC`..`WAMCP_INTEG_QUIET_MAX_SEC`; between every
   send the harness adds `500ms + up to 250ms` of jitter (`IntraSendDelay`).

See `integration/harness/` for the implementations.

## Interpreting pass / fail

- **Green** (`ok`) — the category passed; all webhook deliveries matched
  goldens and all MCP tool responses matched expectations.
- **Skipped** (`SKIP`) — `WAMCP_INTEG_SECOND_JID` is unset or fixtures are
  missing. Expected on unprivileged machines and in CI.
- **Red** (`FAIL`) — either a behavioral gap (a payload shape changed without
  a golden update, a message went missing) or a ban-signal was received mid-run.
  See Troubleshooting.

Every failure surface the correlation ID in the error message so you can
cross-reference the in-process delivery log at `data/whatsapp.log`.

## Troubleshooting

| Symptom                                                       | Cause                                 | Fix                                                                                                      |
|---------------------------------------------------------------|---------------------------------------|----------------------------------------------------------------------------------------------------------|
| `stale run-lock at integration/.runlock`                      | Previous run was interrupted          | Delete the file **or** set `WAMCP_INTEG_ALLOW_RESTART=true` for one run after confirming no work was lost |
| `fixtures not found at integration/.fixtures.json`            | Bootstrap not run                     | Run `go run -tags integration ./integration/cmd/bootstrap seed`                                          |
| `circuit breaker tripped (ban/block/auth-fail): connection.*` | WhatsApp signaled a ban-adjacent event| Stop running the suite. Let the account cool for hours, inspect `data/whatsapp.log`, escalate to human review |
| `send budget exceeded: cap=200 used=201`                      | A test looped                         | Lower the loop count in the offending test; bump `WAMCP_INTEG_SEND_CAP` only after confirming no abuse   |
| `not logged in; scan QR via main binary first`                | Session DB missing                    | Run `./whatsapp-mcp` and scan the QR, then re-run bootstrap                                              |

## Regenerating goldens

Goldens live under `integration/testdata/<category>/<scenario>.json`. When a
webhook payload legitimately grows a new field (additive, documented in
`webhook/payloads_*.go`), re-run with `-update`, inspect the resulting git
diff, and commit the updated goldens alongside the payload change.

```bash
go test -tags integration -update ./integration/...
git diff integration/testdata/
```

Never commit a golden that contains your own phone number or a raw JID —
`harness.Normalize` redacts them pre-save, but audit the diff to confirm the
five redaction classes (`<TS>`, `<MSG_ID>`, `<JID>`, `<NONCE>`, `<SIG>`) did
their job.
