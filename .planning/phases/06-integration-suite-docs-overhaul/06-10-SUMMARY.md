---
phase: 06-integration-suite-docs-overhaul
plan: 10
subsystem: docs
tags: [docs, mintlify, scaffold, DOCS-02]
requires: [06-03]
provides:
  - "Mintlify site config (docs/docs.json)"
  - "DOCS-02 public architecture doc"
  - "Getting Started + Deployment doc groups"
affects: [docs/]
tech-stack:
  added: [Mintlify]
  patterns: [mdx-frontmatter, mintlify-cardgroup, mintlify-paramfield]
key-files:
  created:
    - docs/docs.json
    - docs/introduction.mdx
    - docs/quickstart.mdx
    - docs/configuration.mdx
    - docs/architecture.mdx
    - docs/deployment-docker.mdx
    - docs/deployment-binary.mdx
  modified: []
decisions:
  - "Repository URL hardcoded as github.com/SebastienMelki/whatsapp-mcp (verified via git remote)"
  - "Configuration page documents runtime env vars only — WAMCP_INTEG_* vars deferred to integration-suite page (plan 06-11)"
  - "Architecture page reuses ASCII data-flow diagram instead of importing a Mermaid component, to keep Mintlify deps minimal"
metrics:
  duration: ~10min
  completed: 2026-04-25
---

# Phase 06 Plan 10: Mintlify Scaffold + Core Pages Summary

Scaffolded the Mintlify documentation site with `docs.json` and authored the
6 handwritten core pages (introduction, quickstart, configuration,
architecture, deployment-docker, deployment-binary), satisfying DOCS-02 and
unblocking the Wave 5 sibling plan 06-11 (which adds contributing/testing/
integration-suite/webhook-signing) and the generated reference plans
06-08/09 (mcp-reference, webhooks-reference).

## What was built

### Task 1 — site config + Getting Started group

- `docs/docs.json` — valid JSON; `$schema` + `theme: mint`; WhatsApp green
  palette (`#25D366` / `#128C7E`); navigation with two tabs (Documentation,
  API Reference) and 5 groups; GitHub link in navbar + footer.
- `docs/introduction.mdx` (58 lines) — landing page covering what
  whatsapp-mcp is, who it's for, the typed-webhook + MCP-tools value-prop,
  and a CardGroup pointing to the next pages.
- `docs/quickstart.mdx` (99 lines) — Docker one-liner, Compose recipe,
  build-from-source path, QR pairing, `/health` verification, ROADMAP SC#4
  (<15 min deploy).
- `docs/configuration.mdx` (139 lines) — every runtime env var from
  `config/config.go` (Server, Logging, Storage, WhatsApp, Webhooks groups)
  plus the `MEDIA_AUTO_DOWNLOAD_*` and `TIMEZONE` vars from
  `whatsapp/config.go`; quick-reference table + per-var `<ParamField>`
  blocks; explicit pointer to `/integration-suite` for the test-only
  `WAMCP_INTEG_*` vars (which intentionally live elsewhere).

Commit: `f54d70b`

### Task 2 — Architecture + Deployment groups (DOCS-02)

- `docs/architecture.mdx` (153 lines) — distilled `.planning/codebase/ARCHITECTURE.md`
  for a public audience: module layout, `WhatsAppClient` domain interface,
  whatsmeow adapter isolation (CI grep invariant called out as a `<Note>`),
  storage repository boundary (sqlc vs hand-written dynamic queries),
  webhook prefix-match taxonomy, MCP composition, ASCII data-flow diagram,
  unit / integration testing split.
- `docs/deployment-docker.mdx` (137 lines) — GHCR pull-and-run, full
  Compose file embedded, volume layout, upgrade flow, troubleshooting list.
- `docs/deployment-binary.mdx` (146 lines) — `make build`, full
  `whatsapp-mcp.service` systemd unit with hardening directives, install
  script, two upgrade paths (`git pull && make build` or `go install`),
  troubleshooting list.

Commit: `5e4b430`

## Verification

All automated checks from the plan passed:

- `python3 -c "import json; json.load(open('docs/docs.json'))"` — valid JSON.
- File line counts: introduction 58 (≥30), quickstart 99 (≥50),
  configuration 139 (≥40), architecture 153 (≥80), deployment-docker 137
  (≥40), deployment-binary 146 (≥40).
- `grep` checks: `mintlify.com/schema.json`, `"theme": "mint"`, `#25D366`
  in `docs.json`; `WhatsAppClient` in `architecture.mdx`; `docker run` in
  `deployment-docker.mdx`; `make build` and `systemd` / `whatsapp-mcp.service`
  in `deployment-binary.mdx`; YAML frontmatter present on every `.mdx`.

## Deviations from plan

None — plan executed exactly as written. The `Repository URL` instruction
already pointed at `SebastienMelki/whatsapp-mcp`; `git config --get
remote.origin.url` confirmed `git@github.com:SebastienMelki/whatsapp-mcp.git`
at execution time, so no substitution was needed.

## Known Stubs

None — every page is wired to real content. The four pages referenced in
`docs.json` but not authored here (`contributing`, `testing`,
`integration-suite`, `webhook-signing`) are owned by the parallel sibling
plan 06-11; the two reference pages (`mcp-reference`, `webhooks-reference`)
are owned by 06-08/09 (already shipped). The site does not lint clean
**until those plans land**, which is by design for Wave 5.

## Self-Check: PASSED

Files verified:

- FOUND: docs/docs.json
- FOUND: docs/introduction.mdx
- FOUND: docs/quickstart.mdx
- FOUND: docs/configuration.mdx
- FOUND: docs/architecture.mdx
- FOUND: docs/deployment-docker.mdx
- FOUND: docs/deployment-binary.mdx

Commits verified:

- FOUND: f54d70b — docs(06-10): scaffold Mintlify site + introduction/quickstart/configuration
- FOUND: 5e4b430 — docs(06-10): architecture + deployment runbooks (DOCS-02)
