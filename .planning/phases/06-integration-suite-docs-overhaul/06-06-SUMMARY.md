---
phase: 06-integration-suite-docs-overhaul
plan: 06
subsystem: integration
tags: [integration, mcp, goldens, coverage-audit]
requires:
  - 06-04 (TestRig assembly with adapter + storage + webhook manager)
provides:
  - MCPTestClient (in-process MCP-tool invoker for the integration suite)
  - TestMCPAllTools (per-tool execution + coverage_audit subtest)
  - integration/testdata/mcp/<tool>.json placeholder goldens (13 tools)
affects:
  - integration/helpers.go (TestRig.MCP wiring)
  - mcp/server.go (RegisteredToolNames accessor)
tech-stack:
  added: []
  patterns:
    - in-process MCP dispatch via server.ListTools()[name].Handler
    - normalized JSON envelope {tool, content, is_error} per tool call
    - coverage_audit subtest as a drift tripwire for new MCP tools
key-files:
  created:
    - integration/mcp_all_tools_test.go
    - integration/testdata/mcp/README.md
    - integration/testdata/mcp/list_chats.json
    - integration/testdata/mcp/get_chat_messages.json
    - integration/testdata/mcp/search_messages.json
    - integration/testdata/mcp/find_chat.json
    - integration/testdata/mcp/send_message.json
    - integration/testdata/mcp/load_more_messages.json
    - integration/testdata/mcp/get_my_info.json
    - integration/testdata/mcp/get_reactions_for_message.json
    - integration/testdata/mcp/get_edit_history.json
    - integration/testdata/mcp/get_poll_votes.json
    - integration/testdata/mcp/get_call_log.json
    - integration/testdata/mcp/get_chat_receipts.json
    - integration/testdata/mcp/get_connection_state.json
  modified:
    - integration/mcp_client.go (Task 1, prior commit)
    - integration/helpers.go (Task 1, prior commit)
    - mcp/server.go (Task 1, prior commit — RegisteredToolNames accessor)
decisions:
  - Dispatch through server.ListTools()[name].Handler to avoid spinning up SSE/stdio transports while still exercising the production handler unchanged.
  - Wrap handler text output in a stable {tool, content, is_error} envelope so DOCS-03 generators have a uniform top-level shape across tools.
  - Use the actual tool names registered in mcp/tools.go (13 tools) rather than the plan frontmatter's stale list (which referenced search_contacts, get_reactions, get_receipts, get_polls, get_pending_mutations — none of which are registered).
metrics:
  completed: "2026-04-25"
  duration_minutes: ~15
---

# Phase 6 Plan 06: TestMCPAllTools coverage audit + MCP goldens Summary

In-process `MCPTestClient` dispatches every MCP tool registered by `mcp/tools.go` against the live integration rig and asserts a normalized JSON golden per tool, with a `coverage_audit` subtest that fails if any future tool addition skips the contract.

## What was built

- **`MCPTestClient`** (`integration/mcp_client.go`, committed in prior attempt as `fb065c0`): wraps an in-process `*mcpserver.MCPServer`, exposes `Call(ctx, t, name, args) []byte` and `ListToolNames() []string`. Dispatch goes through `GetServer().ListTools()[name].Handler` — the same path the mcp-go SSE/stdio transports use — so handler logic is exercised unchanged without any transport.
- **`mcpserver.RegisteredToolNames()`** (`mcp/server.go`, also in `fb065c0`): public accessor over `server.ListTools()` so the coverage audit can enumerate registered tools without depending on mcp-go internals.
- **`TestMCPAllTools`** (`integration/mcp_all_tools_test.go`): one subtest per tool plus a `coverage_audit` subtest. Tools covered: `list_chats`, `get_chat_messages`, `search_messages`, `find_chat`, `send_message`, `load_more_messages`, `get_my_info`, `get_reactions_for_message`, `get_edit_history`, `get_poll_votes`, `get_call_log`, `get_chat_receipts`, `get_connection_state` (13 total).
- **13 placeholder goldens** under `integration/testdata/mcp/` plus a `README.md` describing the regenerate workflow (`go test -tags integration -update -run TestMCPAllTools ./integration/...`) and the no-raw-JID pitfall.

## Verification

- `go vet -tags integration ./integration/...` exits 0.
- `find integration/testdata/mcp -name '*.json' | wc -l` = 13.
- Every JSON golden parses as valid JSON.
- No JSON golden contains a raw `@s.whatsapp.net` / `@g.us` / `@lid` / `@broadcast` JID — the regex hit only the README's own documentation prose, which is expected.
- `coverage_audit` would fail loudly if any registered tool lacked a case row (runtime behavior, validated by the audit logic).

## Deviations from Plan

### [Rule 1 - Plan correctness] Tool name list reconciled against `mcp/tools.go`

- **Found during:** Task 2 case-list construction.
- **Issue:** The plan's `files_modified` frontmatter listed five non-existent tool goldens (`search_contacts.json`, `get_reactions.json`, `get_receipts.json`, `get_polls.json`, `get_pending_mutations.json`) and was missing five real tools (`load_more_messages`, `get_my_info`, `get_reactions_for_message`, `get_edit_history`, `get_chat_receipts`). The plan was authored against a hypothesised future tool set that was never wired into `mcp/tools.go`.
- **Fix:** Built the case list and golden corpus from the actual `m.server.AddTool(mcp.NewTool("…"))` registrations in `mcp/tools.go` (13 tools as of `3c50468`). The `coverage_audit` subtest acts as the canary — if `mcp/tools.go` gains or loses a tool, the test fails until the corpus is updated.
- **Files affected:** `integration/mcp_all_tools_test.go`, `integration/testdata/mcp/*.json`.
- **Commit:** `8065ab4`.

### [Pre-attempt context] Task 1 was committed in a previous executor run

- **Found during:** Worktree state inspection at executor startup — `git log --oneline` showed `fb065c0 feat(06-06): MCPTestClient in-process wrapper + TestRig wiring` already on `main`. The orchestrator's hard-reset instruction did not roll back below it (the reflog confirms `fb065c0` was created locally on top of `3c50468`, not pulled from a remote).
- **Resolution:** Verified the existing `mcp_client.go`, `helpers.go`, and `mcp/server.go` changes against the plan's Task 1 acceptance criteria — all four criteria pass (`go vet` clean, `MCPTestClient`/`NewMCPTestClient`/`Call`/`ListToolNames` declared, `NewMCPTestClient` constructed inside `TestRig.Start`, `Call` body invokes `mcp.CallToolRequest` via the production handler). No re-implementation needed; this run executed only Task 2 and the SUMMARY.
- **Commit:** Task 1 lives in `fb065c0` (prior attempt); Task 2 in `8065ab4` (this run); SUMMARY in the metadata commit that follows.

## Commits

- `fb065c0` — feat(06-06): MCPTestClient in-process wrapper + TestRig wiring (Task 1, prior attempt)
- `8065ab4` — test(06-06): TestMCPAllTools coverage audit + per-tool placeholder goldens (Task 2)

## Self-Check: PASSED

- `integration/mcp_client.go` — FOUND (committed in `fb065c0`)
- `integration/mcp_all_tools_test.go` — FOUND (committed in `8065ab4`)
- `integration/testdata/mcp/` — FOUND, contains 13 JSON goldens + README.md (committed in `8065ab4`)
- `mcp/server.go` `RegisteredToolNames()` — FOUND (committed in `fb065c0`)
- Commit `fb065c0` — FOUND
- Commit `8065ab4` — FOUND
