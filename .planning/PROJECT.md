# whatsapp-mcp

## What This Is

A Go-based Model Context Protocol (MCP) server that exposes WhatsApp data and messaging operations to MCP clients. It wraps the `whatsmeow` library with SQLite-backed storage, a webhook delivery system, and an HTTP/MCP API — enabling AI agents and other clients to read chats, search messages, send messages, and subscribe to real-time WhatsApp events.

The goal of this milestone is to harden the repo (linting, testing, CI/CD) and expand it into the **de facto WhatsApp MCP tool** — supporting every whatsmeow event category and every WhatsApp message type, with the abstractions and documentation worthy of that positioning.

## Core Value

**A maintainer-grade, comprehensively-tested MCP server for WhatsApp that any developer can trust, extend, and deploy — and that the upstream author could merge every change back into.**

If one thing must hold across this milestone: every change ships upstream-friendly (focused, neutral-toned, fork-only bits isolated) while moving the repo toward complete WhatsApp behavioral coverage, proven continuously by both mocked unit tests and a real-WhatsApp integration suite.

## Requirements

### Validated

<!-- Capabilities already shipped in the current codebase (inferred from codebase map). -->

- ✓ MCP server over HTTP with API-key auth — existing
- ✓ SQLite-backed message, chat, and media storage with migrations — existing
- ✓ WhatsApp Web client integration via whatsmeow (QR login, session restore) — existing
- ✓ Handles core events: Message, HistorySync, Contact, PushName, GroupInfo, Connected/Disconnected/QR/PairSuccess — existing
- ✓ Normalizes common message types: text, image/video/audio/document/sticker, contact(s), location/live-location, polls (partial), reactions (label-only placeholder) — existing
- ✓ Webhook delivery system with worker pool, retry/backoff, and CRUD API (single event category: `message.received` / `message.sent`) — existing
- ✓ MCP tools: find_chat, list_chats, get_chat_messages, load_more_messages, search_messages, send_message, get_my_info — existing
- ✓ Media auto-download with size/type filters — existing
- ✓ Docker build + standalone binary deployment — existing

### Active

<!-- Current scope. Hypotheses until shipped and validated. -->

**Infrastructure & safety (ordered first — quality foundations):**

- [ ] Linting configured (golangci-lint) with sensible strict ruleset and auto-fix where safe
- [ ] Makefile exposing common developer commands (build, test, lint, run, migrate, fmt)
- [ ] Unit test suite with mocked whatsmeow interactions, real SQLite, table-driven style — target meaningful coverage of storage, webhook, and MCP handler layers
- [ ] CI pipeline: golangci-lint + `go test` on every push/PR via GitHub Actions
- [ ] CI build verification: binary + Docker image build cleanly
- [ ] Release automation: tagged releases produce binaries + Docker image published to GHCR
- [ ] Dependency hygiene: Dependabot/Renovate, govulncheck, license scan

**Abstractions & maintainability:**

- [ ] De-duplicate media-type-to-text labeling logic in `whatsapp/handlers.go` (currently duplicated between `handleMessage` and `handleBulkMessage`)
- [ ] Split the ~900-line `whatsapp/handlers.go` into cohesive sub-files (message handling, history sync, contact/push-name, group info, media resolution, chat-info lookup)
- [ ] Introduce a whatsmeow client abstraction/interface boundary so layers above can be unit-tested without touching the real library
- [ ] Migrate all raw SQL queries to `sqlc`-generated type-safe Go code (queries live in `.sql` files, generator emits Go)
- [ ] Introduce a storage interface (e.g. `Store`) that upper layers depend on, instead of raw `*sql.DB` / concrete stores — enables future DB swap and clean test doubles
- [ ] Additional abstraction fixes to be discovered during test/lint work

**WhatsApp behavioral breadth (the "de facto tool" push):**

- [ ] Handle every whatsmeow event category beyond what's currently wired: receipts (delivered/read), presence + chat presence (typing), calls (offer/accept/terminate), group admin events (promote/demote/add/remove/subject/picture/description), app state changes (archive, pin, mute, star), blocklist, privacy settings, identity changes, connection lifecycle webhooks
- [ ] Proper storage + webhook support for every message-type edge case: edits (via ProtocolMessage edit), revokes/deletes, reactions with target message link + emoji (not label-only), polls with questions/options/votes/updates, quoted/reply context extraction, view-once media, disappearing/ephemeral messages, buttons/list/template messages, status broadcasts
- [ ] Expand webhook event taxonomy beyond `message.received` / `message.sent` — add event types for every category above with documented payload shapes
- [ ] Extend MCP surface (tools/prompts/resources) as needed to expose newly supported data to MCP clients

**Integration test suite (new subproject in this repo):**

- [ ] Create an `integration/` (or equivalent) subdirectory with its own module, containing an end-to-end test suite run manually against a real test WhatsApp account
- [ ] Suite proves: send+receive round-trip for every message type, every webhook event type fires with correct payload, every MCP tool returns correctly against known-state test data, history sync + reconnection + session restore work correctly
- [ ] Documented onboarding for any developer with a test WhatsApp number to run the suite locally (manual trigger for now; CI gating deferred)

**Cross-cutting quality:**

- [ ] Observability: structured logging throughout, consistent log levels, request/event tracing hooks
- [ ] Error handling audit: consistent wrapping, boundary validation, user-facing error quality at MCP/webhook boundaries
- [ ] Config hardening: typed config loading, validation on startup, clear defaults, fail-fast on misconfiguration
- [ ] Concurrency audit: review goroutines, locks, worker pools for correctness under load
- [ ] Migrations: review migration tooling and lifecycle; ensure safe forward/backward behavior
- [ ] Security pass: API key handling, webhook signing, input validation, secret management

**Docs overhaul:**

- [ ] Rewrite README (currently "dumb") to properly explain what the tool does, who it's for, quickstart, config, and deployment
- [ ] Architecture doc (or refresh of `.planning/codebase/ARCHITECTURE.md` for public consumption)
- [ ] MCP API reference (tools, prompts, resources with examples)
- [ ] Webhook API reference (all event types with payload schemas and examples)
- [ ] Contributing guide (how to run tests, linter, integration suite; coding conventions)

### Out of Scope

<!-- Explicit boundaries with reasoning. -->

- **SaaS-specific features** (multi-tenancy, hosted auth, billing, per-user isolation beyond current API key) — Out of scope for this milestone. Background ambition, but current work must stay upstream-friendly.
- **Fork-specific CI secrets / branding in CI workflows** — CI should use generic workflows with no author-specific secrets baked in, so configs can be PR'd upstream.
- **Voice / video call content capture** — Call *events* are in scope (log offer/accept/terminate), but recording or interacting with call media is not.
- **Breaking changes to existing MCP tool signatures** — Additions yes, incompatible changes no; upstream users rely on the current tool contract.
- **Switching off whatsmeow** — The whatsmeow client is the core of this tool; replacing it is not in scope.
- **Actually replacing SQLite in this milestone** — SQLite stays as the concrete DB. The storage layer will be abstracted behind an interface so a future swap becomes possible, but no alternative backend is implemented now.
- **Running integration suite in CI (for now)** — Manual-only to start; avoids credential handling in CI and quota exhaustion. Revisit after suite is stable.

## Context

- **Brownfield initialization.** The repo already has a working implementation of a WhatsApp MCP server in Go, mapped under `.planning/codebase/` as of 2026-04-21. This milestone is expansion + hardening, not a greenfield build.
- **Fork of upstream.** This is a personal fork of the original `whatsapp-mcp` project; the user wants to be a good citizen and keep changes cleanly PR-able back to the original author.
- **Background SaaS direction.** The maintainer is considering a commercial SaaS built on top of this repo, which motivates the investment in maintainability, observability, and behavioral completeness — but no SaaS-specific code lands in this milestone.
- **Current code smells observed at kickoff:** duplicated media-type labeling between `handleMessage` and `handleBulkMessage`; single ~900-line `whatsapp/handlers.go`; whatsmeow not behind a test seam; webhook taxonomy limited to `message.*`; raw SQL scattered through stores (no type-safety, no clean interface seam); docs underdeveloped.
- **Stack stays locked:** Go 1.25.5, whatsmeow, modernc.org/sqlite, mark3labs/mcp-go. See `.planning/codebase/STACK.md` for the full inventory.
- **Testing philosophy:** Two complementary layers — (1) in-repo unit tests with mocked whatsmeow + real SQLite for fast feedback and CI gating, and (2) a separate integration suite against real WhatsApp for behavioral proof, run manually for now.

## Constraints

- **Upstream-friendliness**: Every change must be shape-able as a clean upstream PR — focused, neutral-toned, no fork-specific bits leaking in — Reason: the user wants to be a good citizen to the original author; SaaS ambitions stay separate.
- **Tech stack**: Keep Go + whatsmeow + SQLite + mark3labs/mcp-go — Reason: existing working stack, swapping any of these breaks upstream-friendliness.
- **Backwards compatibility**: Existing MCP tool signatures and webhook payload shapes must not break — Reason: external clients depend on them; only additive changes.
- **No secrets in CI**: CI workflows must be generic and not assume fork-specific credentials — Reason: configs must be upstreamable.
- **Testing**: Unit tests must use mocked whatsmeow with a real SQLite so CI has no network or account dependencies — Reason: reliable CI + no credentials required upstream.
- **Integration suite**: Must be runnable by any developer with their own test WhatsApp number — Reason: otherwise it's fork-only and hard to upstream.

## Key Decisions

| Decision | Rationale | Outcome |
|----------|-----------|---------|
| Stay upstream-friendly across every item | User wants to be a good citizen to the original author; SaaS product is separate long-term path | — Pending |
| Unit tests mock whatsmeow, keep real SQLite | Keeps CI fast and credential-free; real SQLite catches migration/query bugs mocks miss | — Pending |
| Integration test suite as a subdirectory in this repo (its own module), manual-trigger only for now | Co-location makes it easy to keep in sync with code; manual trigger avoids CI credential/quota issues at first | — Pending |
| Expand webhook event taxonomy (beyond `message.*`) rather than overload the existing categories | Richer, future-proof surface; clearer consumer expectations | — Pending |
| Start abstraction refactors with the concrete smells spotted at kickoff (handlers.go dup + size), then discover more through test + lint pressure | Pragmatic — don't speculate, let the tests and lints surface real pain | — Pending |
| Use `sqlc` for all SQL, with a storage interface as the dependency boundary (not raw `*sql.DB`) | Type-safe queries, clean test seams, future DB swappability without rewriting callers | — Pending |
| SaaS-specific features explicitly out of scope for this milestone | Keeps the milestone focused and keeps work upstreamable | — Pending |

## Evolution

This document evolves at phase transitions and milestone boundaries.

**After each phase transition** (via `/gsd-transition`):
1. Requirements invalidated? → Move to Out of Scope with reason
2. Requirements validated? → Move to Validated with phase reference
3. New requirements emerged? → Add to Active
4. Decisions to log? → Add to Key Decisions
5. "What This Is" still accurate? → Update if drifted

**After each milestone** (via `/gsd-complete-milestone`):
1. Full review of all sections
2. Core Value check — still the right priority?
3. Audit Out of Scope — reasons still valid?
4. Update Context with current state

---
*Last updated: 2026-04-21 after initialization*
