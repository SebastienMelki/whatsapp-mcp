---
phase: 06-integration-suite-docs-overhaul
plan: 11
subsystem: docs
tags: [docs, readme, mintlify, contributing, webhook-signing, integration-suite]
requires: [06-03]
provides: [README-rewrite, docs/contributing.mdx, docs/testing.mdx, docs/webhook-signing.mdx, docs/integration-suite.mdx]
affects: [README.md]
tech-stack:
  added: []
  patterns: [mintlify-mdx, codegroup-multilang, paramfield-env-vars]
key-files:
  created:
    - docs/contributing.mdx
    - docs/testing.mdx
    - docs/webhook-signing.mdx
    - docs/integration-suite.mdx
  modified:
    - README.md
decisions:
  - Dropped upstream-friendly framing from contributing.mdx per D-00 (user memory explicitly opted out for whatsapp-mcp); retained one-concern-per-PR discipline as general good practice
  - Used GHCR/SebastienMelki fork URLs in README per Warning 8 fix in plan
  - Preserved badges and GPLv3 license declaration in README rewrite
  - integration/README.md retained as repo-local quick reference; integration-suite.mdx is a reshaped Mintlify variant
metrics:
  duration: ~10 min
  tasks-completed: 2
  files-created: 4
  files-modified: 1
  date: 2026-04-25
requirements: [DOCS-01, DOCS-05]
---

# Phase 06 Plan 11: README rewrite + handwritten docs port — Summary

Rewrote top-level README per D-10 (short landing + link to docs site) and
ported four handwritten docs into Mintlify MDX pages (`contributing`,
`testing`, `webhook-signing`, `integration-suite`). With wave 5 sibling
06-10's pages, the Mintlify Documentation tab is now feature-complete
ahead of plan 06-12's wiring + closeout.

## Tasks Completed

| Task | Name | Commit | Files |
|------|------|--------|-------|
| 1 | README rewrite + integration-suite.mdx | 8ce29cf | README.md, docs/integration-suite.mdx |
| 2 | contributing.mdx + testing.mdx + webhook-signing.mdx | 347968a | docs/contributing.mdx, docs/testing.mdx, docs/webhook-signing.mdx |

## Acceptance Criteria

- README.md is 65 lines (within ≤120 cap, ≥30 floor)
- README.md links to https://whatsapp-mcp.mintlify.app
- README.md contains both Docker (`ghcr.io/sebastienmelki/whatsapp-mcp`) and source-build (`make build`) commands
- README.md preserves GPLv3 license declaration and badges from prior version
- docs/integration-suite.mdx (175 lines) — frontmatter + Warning + ParamField for each `WAMCP_INTEG_*` var
- docs/contributing.mdx (179 lines) — frontmatter, references `make test` / `make lint`, no `upstream-friendly` framing
- docs/testing.mdx (153 lines) — frontmatter, mentions testify + table-driven + `:memory:` SQLite
- docs/webhook-signing.mdx (180 lines) — frontmatter, `X-WA-Signature` format, `<CodeGroup>` wrapping Go + Node.js + Python verifiers

## Deviations from Plan

None — plan executed as written. The remote URL check (`git config --get remote.origin.url`) confirmed `git@github.com:SebastienMelki/whatsapp-mcp.git`, matching the URLs in the plan.

## Key Decisions

1. **Drop upstream-friendly framing in contributing.mdx (D-00).** Per the
   user's memory note (`project_whatsapp_mcp_upstream_dropped`), the
   upstream-friendly constraint is no longer in force for this project.
   The phrase "could merge into upstream" was removed; "one concern per
   PR" stays as general engineering hygiene.
2. **Keep `integration/README.md` alongside `docs/integration-suite.mdx`.**
   The repo-local README serves developers working inside `integration/`;
   the Mintlify page is the public surface. Plan explicitly forbids
   deletion.
3. **Preserve GPLv3 license declaration in README.** Plan calls for short
   README but mandates license preservation.

## Self-Check: PASSED

- README.md exists (65 lines)
- docs/contributing.mdx exists (179 lines)
- docs/testing.mdx exists (153 lines)
- docs/webhook-signing.mdx exists (180 lines)
- docs/integration-suite.mdx exists (175 lines)
- Commit 8ce29cf present in git log
- Commit 347968a present in git log
