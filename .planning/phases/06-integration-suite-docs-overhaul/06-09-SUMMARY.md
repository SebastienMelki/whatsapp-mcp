---
phase: 06-integration-suite-docs-overhaul
plan: 09
subsystem: docs
tags: [docs, webhooks, generator, ast, mintlify]
requires:
  - webhook.EventType + webhook.AllEventTypes (Phase 4/5)
  - webhook/payloads_*.go canonical struct types
  - integration/testdata/webhooks/<category>/*.json goldens (Phase 5)
  - cmd/docs CLI dispatch (plan 06-08)
provides:
  - cmd/docs/webhooks.go AST-based generator
  - eventToPayloadStruct mapping table (drift-gated)
  - docs/webhooks-reference.mdx (61 events, deterministic)
affects:
  - cmd/docs/main.go (stub removed; dispatch unchanged)
tech-stack:
  added: []
  patterns:
    - go/parser + go/doc AST walk over the webhook package
    - explicit constant→struct mapping table with drift-gate test
    - reflect.StructTag for json tag parsing (omitempty → required=false)
    - go/printer to stringify ast.Expr field types (handles maps, slices, pointers)
    - alphabetical sort by EventType literal value (not Go identifier) for stable output
    - atomic write via tmp+rename mirrors plan 06-08 mcp.go
key-files:
  created:
    - cmd/docs/webhooks.go
    - cmd/docs/webhooks_test.go
    - docs/webhooks-reference.mdx
  modified:
    - cmd/docs/main.go
decisions:
  - Used `go/doc` package's two-tier const lookup (`docPkg.Consts` ∪ `docPkg.Types[i].Consts`). When constants are typed with a named local type (like `EventType`), `go/doc` attaches them to that *doc.Type's Consts slice, NOT the package-level Consts. Walking both is robust and harmless if either is empty.
  - Skip `*_test.go` files via parser filter so test-only types/consts never leak into the reference.
  - Skip type aliases (`ts.Assign.IsValid()`) when harvesting struct definitions — the alias target is already harvested under its canonical name and the eventToPayloadStruct map points every alias-fronted EventType to that canonical struct.
  - Sort events by literal string value (e.g. "account.identity_changed" < "blocklist.updated") not Go identifier so the doc's section order matches what consumers see on the wire.
  - Drift gate is a length-equality assertion, NOT a per-key reverse lookup. webhook.AllEventTypes is the single source of truth for the count; if a new EventType is added without updating eventToPayloadStruct, the test fails immediately and the generator's harvest still works (events appear without payload sections).
  - Pipe characters in field godoc are escaped (`\|`) so they don't terminate Markdown table cells. Defensive — affects ConnectionEventData.Reason / EventKind enums that look like `"a"|"b"|"c"`.
metrics:
  duration: ~20 min
  completed: 2026-04-25
---

# Phase 06 Plan 09: cmd/docs webhook reference generator (DOCS-04) Summary

DOCS-04: shipped `cmd/docs webhooks` — an AST walker over `./webhook` that harvests every `EventType` constant + matching payload struct + integration goldens and emits a deterministic 61-event Mintlify MDX reference at `docs/webhooks-reference.mdx`.

## What Was Built

**Task 1 — AST walker generator (TDD).** Created `cmd/docs/webhooks.go` with `generateWebhookReference(outPath, webhookPkgPath, goldenDir)`. Uses `go/parser.ParseDir` (skipping `_test.go`) + `go/doc.New` to walk the `webhook` package. `harvestEventTypes` collects every constant of declared type `EventType` from both `docPkg.Consts` and `docPkg.Types[i].Consts` (the latter is where `go/doc` actually parks named-type constants). `harvestPayloadStructs` enumerates non-alias struct types, parses each field's `json` tag with `reflect.StructTag` to derive JSON name + required/omitempty, and stringifies the type expression via `go/printer`.

For each event (sorted alphabetically by literal value), the generator emits an H2 header, the constant's godoc, a `### Payload (StructName)` section with a Markdown table of fields, and (when `integration/testdata/webhooks/<category>/<scenario>.json` exists) a `### Example` block with the golden inlined inside a fenced ```json``` (triple-backtick escape mirrors plan 06-08).

The static `eventToPayloadStruct` table maps each EventType identifier to its canonical struct. Type aliases (e.g. `MessageReceivedPayload = MessageEventData`) are handled by always pointing the map at the underlying struct, so the alias-vs-original distinction is invisible to documentation consumers.

**Stub removal.** Deleted the `generateWebhookReference` stub from `cmd/docs/main.go` (plan 06-08 placeholder) plus its now-unused `errors` import. Subcommand dispatch in `main()` is unchanged — same call sites, real implementation.

## Verification

- `go build ./cmd/docs/...` → succeeds
- `go vet ./cmd/docs/...` → clean
- `go test -race ./cmd/docs/... -count=1` → 8 tests PASS (3 mcp + 5 webhook)
- `go test -race ./mcp/... ./webhook/... -count=1` → no regressions (all PASS)
- `go run ./cmd/docs webhooks` → emits `docs/webhooks-reference.mdx` (~2050 lines, 61 H2 event sections)
- Two consecutive runs → identical md5 (`a09f02fc87a30f7774bcb3660fdbc6ef`)
- `! grep -q 'not implemented' cmd/docs/main.go` → stub gone
- Generated MDX contains `## ` + each of: `message.received`, `message.edited`, `receipt.delivered`, `group.member_added`, `call.offer`, `connection.connected`, `connection.temp_banned`, `poll.voted`
- Drift gate: `len(eventToPayloadStruct) == len(webhook.AllEventTypes) == 61`

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Wrong source for typed constants in go/doc**
- **Found during:** Task 1 (first test run)
- **Issue:** Initial implementation iterated only `docPkg.Consts` and got zero results. The plan's pseudocode hand-wove this. `go/doc` actually attaches constants typed with a package-local named type (like `EventType`) to that type's `*doc.Type.Consts` slice, NOT the package-level `docPkg.Consts`.
- **Fix:** `harvestEventTypes` now walks both: `append(docPkg.Consts..., docPkg.Types[i].Consts...)`. Robust if upstream ever changes attribution.
- **Files modified:** `cmd/docs/webhooks.go` (`harvestEventTypes`)
- **Commit:** c2c9f33

**2. [Rule 1 - Bug] Wrong type assertion on cv.Decl / t.Decl**
- **Found during:** Task 1 (first `go vet`)
- **Issue:** Plan code wrote `cv.Decl.(*ast.GenDecl)` but `*doc.Value.Decl` is already typed as `*ast.GenDecl` in the `go/doc` API — the type assertion is invalid (vet error: "is not an interface"). Same for `*doc.Type.Decl`.
- **Fix:** Removed the type assertion; just nil-check the field directly.
- **Files modified:** `cmd/docs/webhooks.go` (both harvest functions)
- **Commit:** c2c9f33

**3. [Rule 2 - Correctness] Pipe-character escape in field doc cells**
- **Found during:** Task 1 (inspecting generated MDX for ConnectionEventData)
- **Issue:** Several payload field godocs contain `|` (e.g. `"a"|"b"|"c"` enum hints) which would terminate a Markdown table cell mid-row.
- **Fix:** `singleLine` escapes `|` to `\|` in addition to collapsing newlines.
- **Files modified:** `cmd/docs/webhooks.go` (`singleLine`)
- **Commit:** c2c9f33

**4. [Rule 2 - Correctness] Skip `*_test.go` files in parser**
- **Found during:** Implementation
- **Issue:** Parsing all files in `./webhook` would surface test-only types/consts in the reference (e.g. fixtures, helper structs). The plan didn't mention this filter.
- **Fix:** `parser.ParseDir` filter rejects any filename ending in `_test.go`.
- **Files modified:** `cmd/docs/webhooks.go` (`generateWebhookReference`)
- **Commit:** c2c9f33

### Architectural Deviations

None.

## Authentication Gates

None encountered.

## TDD Gate Compliance

- RED commit `2ef57fe` — `test(06-09): add failing tests for webhook reference generator` (build fails: `undefined: eventToPayloadStruct`).
- GREEN commit `c2c9f33` — `feat(06-09): implement webhook reference generator (DOCS-04)` (all 5 webhook tests + 3 mcp regression tests PASS).
- No REFACTOR commit needed.

## Known Stubs

None. Stub from plan 06-08 was removed as part of this plan (acceptance criterion).

## Files Created / Modified

| File | Status | Purpose |
| --- | --- | --- |
| `cmd/docs/webhooks.go` | created | AST-based webhook reference generator |
| `cmd/docs/webhooks_test.go` | created | RED→GREEN tests: determinism + coverage + frontmatter + golden embedding + drift gate |
| `cmd/docs/main.go` | modified | Removed stub `generateWebhookReference` and unused `errors` import |
| `docs/webhooks-reference.mdx` | created (generated) | Initial generated reference covering all 61 event types |

## Commits

| Hash | Message |
| --- | --- |
| `2ef57fe` | test(06-09): add failing tests for webhook reference generator |
| `c2c9f33` | feat(06-09): implement webhook reference generator (DOCS-04) |

## Self-Check: PASSED

- `cmd/docs/webhooks.go` — FOUND
- `cmd/docs/webhooks_test.go` — FOUND
- `cmd/docs/main.go` modified (stub gone) — FOUND
- `docs/webhooks-reference.mdx` (61 H2 sections) — FOUND
- Commits `2ef57fe`, `c2c9f33` — FOUND in `git log`
