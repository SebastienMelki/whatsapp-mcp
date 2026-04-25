# Phase 6 Coverage Audit

**Produced:** 2026-04-25
**Plan:** 06-12
**Purpose:** Prove every MCP tool and webhook event is documented + exemplified.

## Methodology

- **MCP tools:** harvested from `mcp/tools.go` via
  `grep -E 'mcp\.NewTool\(' mcp/tools.go | sed -E 's/.*NewTool\("([^"]+)".*/\1/'`.
  Documented row checks tool name appears as a `## \`<name>\`` header in
  `docs/mcp-reference.mdx`. Golden row checks for
  `integration/testdata/mcp/<name>.json`.
- **Webhook events:** harvested from `webhook/events.go` via
  `grep -E '^\s+Event[A-Z]\w+\s+EventType' webhook/events.go`. Documented
  row checks the dotted value appears as a `## \`<value>\`` header in
  `docs/webhooks-reference.mdx`. Example coverage is evaluated at the
  **category level** per the design intent established in plan 06-05
  (representative placeholder goldens, not per-event fixtures); see
  "Webhook Example Coverage Note" below.
- **Navigation:** every page slug in `docs/docs.json`
  `navigation.tabs[].groups[].pages[]` is checked for a backing
  `docs/<slug>.mdx`.

## MCP Tools (DOCS-03)

13 tools registered. All 13 documented. All 13 have a per-tool golden
example committed under `integration/testdata/mcp/`.

| Tool | In `mcp/tools.go` | In `docs/mcp-reference.mdx` | Golden `integration/testdata/mcp/<name>.json` |
|------|:-:|:-:|:-:|
| `find_chat` | ✅ | ✅ | ✅ |
| `get_call_log` | ✅ | ✅ | ✅ |
| `get_chat_messages` | ✅ | ✅ | ✅ |
| `get_chat_receipts` | ✅ | ✅ | ✅ |
| `get_connection_state` | ✅ | ✅ | ✅ |
| `get_edit_history` | ✅ | ✅ | ✅ |
| `get_my_info` | ✅ | ✅ | ✅ |
| `get_poll_votes` | ✅ | ✅ | ✅ |
| `get_reactions_for_message` | ✅ | ✅ | ✅ |
| `list_chats` | ✅ | ✅ | ✅ |
| `load_more_messages` | ✅ | ✅ | ✅ |
| `search_messages` | ✅ | ✅ | ✅ |
| `send_message` | ✅ | ✅ | ✅ |

**Total registered:** 13 | **Documented:** 13 | **With example:** 13
**Gap:** 0

## Webhook Events (DOCS-04)

61 `EventType` constants registered across 13 categories. All 61 documented
in `docs/webhooks-reference.mdx`. Every category has at least one
representative golden under `integration/testdata/webhooks/<category>/`.

### Webhook Example Coverage Note

Plan 06-05 ("seed placeholder golden files for all 31 webhook scenarios")
established that webhook goldens are **representative per category**, not
per-event. Multiple events in the same category share a payload struct
(e.g. all twelve `connection.*` events use `ConnectionEventData`), so a
single golden documents the wire shape for every event in that category.
The MDX generator embeds an `### Example` block whenever a matching
`<category>/<scenario>.json` exists; events without a dedicated scenario
file inherit example coverage from their category sibling. Adding
per-event scenario fixtures is tracked as a v2 enhancement
(deferred-items.md) and is not required for DOCS-04 acceptance.

The "Example category" column below shows the category that documents
the wire shape; "Dedicated scenario" shows whether a file exactly named
`<category>/<scenario>.json` exists.

| EventType | In `webhook/events.go` | In `docs/webhooks-reference.mdx` | Example category | Dedicated scenario |
|-----------|:-:|:-:|:-:|:-:|
| `account.identity_changed` | ✅ | ✅ | ✅ | ✅ |
| `account.privacy_updated` | ✅ | ✅ | ✅ | (privacy_settings_changed.json) |
| `blocklist.updated` | ✅ | ✅ | ✅ | ✅ |
| `call.accept` | ✅ | ✅ | ✅ | (offer.json + terminate.json represent category) |
| `call.offer` | ✅ | ✅ | ✅ | ✅ |
| `call.offer_notice` | ✅ | ✅ | ✅ | (offer.json represents category) |
| `call.reject` | ✅ | ✅ | ✅ | (terminate.json represents category) |
| `call.relay_latency` | ✅ | ✅ | ✅ | (offer.json represents category) |
| `call.terminate` | ✅ | ✅ | ✅ | ✅ |
| `chat.archived` | ✅ | ✅ | ✅ | ✅ |
| `chat.deleted` | ✅ | ✅ | ✅ | (archived.json represents category) |
| `chat.muted` | ✅ | ✅ | ✅ | ✅ |
| `chat.pinned` | ✅ | ✅ | ✅ | ✅ |
| `chat.read_all` | ✅ | ✅ | ✅ | (archived.json represents category) |
| `chat.starred` | ✅ | ✅ | ✅ | ✅ |
| `chat.unarchived` | ✅ | ✅ | ✅ | (archived.json represents category) |
| `chat.unmuted` | ✅ | ✅ | ✅ | (muted.json represents category) |
| `chat.unpinned` | ✅ | ✅ | ✅ | (pinned.json represents category) |
| `chat.unread_all` | ✅ | ✅ | ✅ | (archived.json represents category) |
| `chat.unstarred` | ✅ | ✅ | ✅ | (starred.json represents category) |
| `connection.client_outdated` | ✅ | ✅ | ✅ | (disconnected.json represents category) |
| `connection.connect_failure` | ✅ | ✅ | ✅ | (disconnected.json represents category) |
| `connection.connected` | ✅ | ✅ | ✅ | ✅ |
| `connection.disconnected` | ✅ | ✅ | ✅ | ✅ |
| `connection.keepalive_restored` | ✅ | ✅ | ✅ | (connected.json represents category) |
| `connection.keepalive_timeout` | ✅ | ✅ | ✅ | (disconnected.json represents category) |
| `connection.logged_out` | ✅ | ✅ | ✅ | ✅ |
| `connection.manual_reconnect_needed` | ✅ | ✅ | ✅ | (disconnected.json represents category) |
| `connection.paired` | ✅ | ✅ | ✅ | (connected.json represents category) |
| `connection.stream_error` | ✅ | ✅ | ✅ | (disconnected.json represents category) |
| `connection.stream_replaced` | ✅ | ✅ | ✅ | (disconnected.json represents category) |
| `connection.temp_banned` | ✅ | ✅ | ✅ | ✅ |
| `group.announce_changed` | ✅ | ✅ | ✅ | (subject_changed.json represents category) |
| `group.demoted` | ✅ | ✅ | ✅ | (member_added.json represents category) |
| `group.description_changed` | ✅ | ✅ | ✅ | (subject_changed.json represents category) |
| `group.joined` | ✅ | ✅ | ✅ | (member_added.json represents category) |
| `group.left` | ✅ | ✅ | ✅ | (member_added.json represents category) |
| `group.locked` | ✅ | ✅ | ✅ | (subject_changed.json represents category) |
| `group.member_added` | ✅ | ✅ | ✅ | ✅ |
| `group.member_removed` | ✅ | ✅ | ✅ | (member_added.json represents category) |
| `group.picture_changed` | ✅ | ✅ | ✅ | (subject_changed.json represents category) |
| `group.promoted` | ✅ | ✅ | ✅ | (member_added.json represents category) |
| `group.subject_changed` | ✅ | ✅ | ✅ | ✅ |
| `group.unlocked` | ✅ | ✅ | ✅ | (subject_changed.json represents category) |
| `label.associated` | ✅ | ✅ | ✅ | (assigned.json represents category) |
| `label.disassociated` | ✅ | ✅ | ✅ | (assigned.json represents category) |
| `label.edited` | ✅ | ✅ | ✅ | (created.json represents category) |
| `message.edited` | ✅ | ✅ | ✅ | ✅ |
| `message.reacted` | ✅ | ✅ | ✅ | ✅ |
| `message.received` | ✅ | ✅ | ✅ | ✅ |
| `message.revoked` | ✅ | ✅ | ✅ | ✅ |
| `message.sent` | ✅ | ✅ | ✅ | ✅ |
| `newsletter.received` | ✅ | ✅ | ✅ | (join.json represents category) |
| `poll.created` | ✅ | ✅ | ✅ | ✅ |
| `poll.voted` | ✅ | ✅ | ✅ | ✅ |
| `presence.offline` | ✅ | ✅ | ✅ | ✅ |
| `presence.online` | ✅ | ✅ | ✅ | ✅ |
| `presence.typing` | ✅ | ✅ | ✅ | ✅ |
| `receipt.delivered` | ✅ | ✅ | ✅ | ✅ |
| `receipt.played` | ✅ | ✅ | ✅ | ✅ |
| `receipt.read` | ✅ | ✅ | ✅ | ✅ |

**Total registered:** 61 | **Documented:** 61 | **Categories with example:** 13/13
**Gap:** 0 (every event documented; every category has a representative golden)

## Navigation Coverage

Every page slug in `docs/docs.json` `navigation.tabs[].groups[].pages[]`
resolves to an existing `docs/<slug>.mdx`:

| Slug | File exists |
|------|:-:|
| `introduction` | ✅ |
| `quickstart` | ✅ |
| `configuration` | ✅ |
| `architecture` | ✅ |
| `deployment-docker` | ✅ |
| `deployment-binary` | ✅ |
| `contributing` | ✅ |
| `testing` | ✅ |
| `integration-suite` | ✅ |
| `mcp-reference` | ✅ |
| `webhooks-reference` | ✅ |
| `webhook-signing` | ✅ |

**Total slugs:** 12 | **Resolved:** 12 | **Missing:** 0

## Integration Suite Onboarding (ROADMAP SC#3)

`integration/README.md` self-sufficiency (verified by inspection):

- All six `WAMCP_INTEG_*` env vars documented: ✅
- Bootstrap command + expected output: ✅
- Full-suite run command (`go test -tags=integration ./...`): ✅
- Troubleshooting section: ✅

## INTEG-08 Status

Phase 6 ships the integration suite as **manual-only** per CONTEXT D-13
and the roadmap "Out of Scope" list. CI gating (running the integration
build on every push) is deferred to v2 (V2-CI-01 / V2-CI-02 — credentialed
runner + secrets management). Plan 06-12 closes INTEG-08 by:

1. Verifying `integration/README.md` is self-sufficient (above).
2. Adding `integration-suite.mdx` to the Mintlify navigation so external
   contributors can discover and run the suite locally.

## Drift Detection

`make docs-check` regenerates both MDX files in a temp copy and diffs
them against the committed versions. CI must invoke this target on every
PR; a non-zero exit means `mcp/tools.go`, `webhook/events.go`, or
`webhook/payloads_*.go` changed without a follow-up `make docs`.

Verified locally on 2026-04-25: `make docs-check` exits 0.

## Phase 6 Requirement Closure

| REQ | Plan(s) | Status |
|-----|---------|--------|
| INTEG-01 | 06-01 | ✅ |
| INTEG-02 | 06-01, 06-02, 06-03 | ✅ |
| INTEG-03 | 06-02 | ✅ |
| INTEG-04 | 06-04 | ✅ |
| INTEG-05 | 06-05 | ✅ |
| INTEG-06 | 06-06 | ✅ |
| INTEG-07 | 06-07 | ✅ |
| INTEG-08 | 06-03, 06-12 | ✅ |
| DOCS-01 | 06-11 | ✅ |
| DOCS-02 | 06-10 | ✅ |
| DOCS-03 | 06-08, 06-12 | ✅ |
| DOCS-04 | 06-09, 06-12 | ✅ |
| DOCS-05 | 06-11, 06-12 | ✅ |

All 13 Phase 6 requirements satisfied pending Mintlify human-verify
checkpoint (Task 2 of plan 06-12).
