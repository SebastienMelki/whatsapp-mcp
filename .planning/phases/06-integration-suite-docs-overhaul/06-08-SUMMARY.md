---
phase: 06-integration-suite-docs-overhaul
plan: 08
subsystem: docs
tags: [docs, mcp, generator, mintlify]
requires:
  - mcp.NewForDocs registry walk
  - mcp-go server.ListTools (v0.43.2)
  - integration/testdata/mcp/*.json goldens (from plan 06-06)
provides:
  - mcp.NewForDocs constructor (tool/prompt/resource registration without WhatsApp deps)
  - mcp.RegisteredToolSchemas accessor returning sorted []mcp.Tool
  - cmd/docs/ CLI binary with mcp/webhooks/all subcommands
  - docs/mcp-reference.mdx generated from source of truth
  - make docs-mcp / make docs-webhooks / make docs targets
affects:
  - mcp/server.go (additive — new exported NewForDocs + RegisteredToolSchemas; RegisteredToolNames now sorted)
  - Makefile (new docs targets appended)
tech-stack:
  added: []
  patterns:
    - atomic file write via tmp+rename for crash safety
    - alphabetical sort for deterministic generator output
    - stub function with TODO marker for follow-up plan (06-09)
key-files:
  created:
    - mcp/server_newfordocs_test.go
    - cmd/docs/main.go
    - cmd/docs/mcp.go
    - cmd/docs/mcp_test.go
    - docs/mcp-reference.mdx
  modified:
    - mcp/server.go
    - Makefile
decisions:
  - Did NOT add a parallel toolNames/toolSchemas registry to MCPServer as the plan suggested — mcp-go v0.43.2 already exposes server.ListTools() returning map[string]*ServerTool, and the existing RegisteredToolNames already used it. RegisteredToolSchemas derives from the same source, keeping a single source of truth.
  - Made RegisteredToolNames sorted (was unsorted) to align with RegisteredToolSchemas and make any caller that joins the two slices stable.
  - Kept the generateWebhookReference stub inside cmd/docs/main.go (not a separate file) per plan instruction; plan 06-09 will replace the function body or extract to webhooks.go.
  - Triple-backtick escape uses backtick+space+backtick rather than HTML entity, preserving readability inside fenced JSON blocks.
metrics:
  duration: ~25 min
  completed: 2026-04-25
---

# Phase 06 Plan 08: cmd/docs MCP reference generator (DOCS-03) Summary

DOCS-03: shipped `cmd/docs` CLI that walks the live mcp-go tool registry via the new `mcp.NewForDocs()` seam and emits a deterministic, golden-backed `docs/mcp-reference.mdx`.

## What Was Built

**Task 1 — `mcp.NewForDocs` seam.** Added a constructor that builds an `MCPServer` with tools/prompts/resources registered but `wa` and `msgRepo` left nil. Registration code only touches `m.server.AddTool/AddPrompt/AddResource` (handler closures capture deps lazily), so a nil-dep server is safe to walk for documentation. Added `RegisteredToolSchemas()` that derives the full `[]mcp.Tool` descriptor list from `server.ListTools()`, sorted alphabetically. `RegisteredToolNames()` is now sorted to match. Test asserts `NewForDocs()` returns non-nil, includes `list_chats`, and that names/schemas are parallel.

**Task 2 — `cmd/docs` generator.** New `cmd/docs/main.go` dispatches `mcp`, `webhooks`, `all` subcommands following `cmd/migrate/main.go`'s shape. The `webhooks` path calls a `generateWebhookReference` stub that returns an error and is marked `TODO(06-09)` — plan 06-09 replaces it. `cmd/docs/mcp.go` emits Mintlify MDX with frontmatter, a "do not edit" preamble, then for each tool: an H2 header, description, sorted `<ParamField>` entries (required/optional from `InputSchema.Required`), and an embedded `integration/testdata/mcp/<tool>.json` golden inside a fenced ```json``` block (with `` ``` `` escape). Output written atomically (tmp + rename). Three tests cover determinism, full tool coverage, and frontmatter shape. `Makefile` gains `docs-mcp`, `docs-webhooks`, `docs` targets and the `.PHONY` line.

## Verification

- `go test -race ./mcp/... -run TestNewForDocs` → PASS
- `go test -race ./cmd/docs/...` → 3 tests PASS (determinism, tool coverage, frontmatter)
- `go test -race ./mcp/... -count=1` → full mcp suite PASS, no regressions
- `make docs-mcp` → emits `docs/mcp-reference.mdx`
- `md5 docs/mcp-reference.mdx` identical across two consecutive runs (`076f28f5…`)
- Generated MDX contains all 13 registered tools (`grep -c '^## \`' = 13`)

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Did not add parallel tool registry to `MCPServer` struct**
- **Found during:** Task 1
- **Issue:** Plan instructed adding `toolNames []string` and `toolSchemas []mcp.Tool` fields plus refactoring every `m.server.AddTool` call site, citing that mcp-go v0.43.2 lacks `ListTools()`. Verified directly with `go doc github.com/mark3labs/mcp-go/server.MCPServer.ListTools` — the method exists and returns `map[string]*ServerTool`. The pre-existing `RegisteredToolNames()` already uses it.
- **Fix:** Implemented `RegisteredToolSchemas()` by deriving from `server.ListTools()` (single source of truth). Avoided touching `mcp/tools.go` entirely — every `AddTool` call site is unchanged. This removes a large diff that would have been unjustified churn.
- **Files modified:** `mcp/server.go` only (no changes to `mcp/tools.go`).
- **Commit:** 7451ef6

**2. [Rule 2 - Correctness] Sorted `RegisteredToolNames()` output**
- **Found during:** Task 1
- **Issue:** `RegisteredToolNames()` iterated a Go map, returning a non-deterministic order. Any caller wanting to align names ↔ schemas would break.
- **Fix:** Added `sort.Strings(names)` to both accessors. Pre-existing test `TestNewMCPServer_RegisteredToolNamesIncludesGetConnectionState` checks membership only, so unaffected.
- **Commit:** 7451ef6

### Architectural Deviations

None.

## Authentication Gates

None encountered.

## TDD Gate Compliance

- RED commit `2be2ae2` — `test(06-08): add failing test for mcp.NewForDocs seam` (test fails to compile: `undefined: NewForDocs`).
- GREEN commit `7451ef6` — `feat(06-08): add mcp.NewForDocs seam for docs generator` (test passes).
- No REFACTOR commit needed (implementation straightforward).

## Known Stubs

- `generateWebhookReference` in `cmd/docs/main.go` returns `errors.New("generateWebhookReference not implemented; plan 06-09 adds it")`. **Intentional** — plan 06-09 replaces it as part of Wave 4 sequential follow-up. The error message is explicit so any caller (including `make docs-webhooks` invoked early) gets a clear actionable failure rather than a silent no-op.

## Files Created / Modified

| File | Status | Purpose |
| --- | --- | --- |
| `mcp/server.go` | modified | Added `NewForDocs()`, `RegisteredToolSchemas()`; sorted `RegisteredToolNames()` |
| `mcp/server_newfordocs_test.go` | created | RED→GREEN test for the NewForDocs seam |
| `cmd/docs/main.go` | created | CLI dispatch for `mcp`/`webhooks`/`all`; webhook stub for plan 06-09 |
| `cmd/docs/mcp.go` | created | DOCS-03 MDX generator |
| `cmd/docs/mcp_test.go` | created | Determinism + coverage + frontmatter tests |
| `Makefile` | modified | New `docs`, `docs-mcp`, `docs-webhooks` targets |
| `docs/mcp-reference.mdx` | created (generated) | Initial generated reference covering all 13 tools |

## Commits

| Hash | Message |
| --- | --- |
| `2be2ae2` | test(06-08): add failing test for mcp.NewForDocs seam |
| `7451ef6` | feat(06-08): add mcp.NewForDocs seam for docs generator |
| `1897731` | feat(06-08): add cmd/docs MCP reference generator (DOCS-03) |

## Self-Check: PASSED

- `mcp/server.go` modified — FOUND
- `mcp/server_newfordocs_test.go` — FOUND
- `cmd/docs/main.go` — FOUND
- `cmd/docs/mcp.go` — FOUND
- `cmd/docs/mcp_test.go` — FOUND
- `Makefile` modified — FOUND
- `docs/mcp-reference.mdx` — FOUND
- Commits `2be2ae2`, `7451ef6`, `1897731` — FOUND in `git log`
