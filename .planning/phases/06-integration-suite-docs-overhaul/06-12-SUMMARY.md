---
phase: 06-integration-suite-docs-overhaul
plan: 12
subsystem: docs
tags: [mintlify, mdx, docs-generator, coverage-audit, makefile]

requires:
  - phase: 06-integration-suite-docs-overhaul
    provides: cmd/docs MCP + webhook generators (06-08, 06-09); Mintlify scaffold (06-10); README/handwritten pages (06-11)
provides:
  - Generated docs/mcp-reference.mdx + docs/webhooks-reference.mdx committed for Mintlify ingestion
  - 06-COVERAGE-AUDIT.md proving 13/13 MCP tools and 61/61 webhook events documented (0 gaps)
  - Hardened Makefile docs targets with `go vet` prereq and new `docs-check` drift detector
  - Human-verified Mintlify site rendering all tools, events, and navigation slugs
affects: [future MCP tool additions, future webhook event additions, CI drift gating, v2 SaaS docs deploy]

tech-stack:
  added: []
  patterns:
    - "Generated MDX committed to repo (Mintlify cannot run Go) with `make docs-check` drift gate"
    - "Coverage audit as a phase-closing artifact tying source-of-truth (mcp/tools.go, webhook/events.go) to docs + goldens"

key-files:
  created:
    - .planning/phases/06-integration-suite-docs-overhaul/06-COVERAGE-AUDIT.md
  modified:
    - docs/mcp-reference.mdx
    - docs/webhooks-reference.mdx
    - Makefile

key-decisions:
  - "Commit generated MDX (Mintlify ingests, doesn't build) and gate drift via `make docs-check`"
  - "Score webhook example coverage at the category level, not per-event — matches plan 06-05 design intent (representative goldens, not 61 fixtures)"
  - "Defer per-event scenario goldens (deferred-items.md #3) to v2 alongside V2-CI-01"

patterns-established:
  - "make docs-check: regenerate to temp dir + diff against committed MDX, exit non-zero on drift — wireable into CI"
  - "Coverage audit groups requirement closure (INTEG-* + DOCS-*) into one matrix at phase end"

requirements-completed: [DOCS-03, DOCS-04, DOCS-05, INTEG-08]

duration: ~25min
completed: 2026-04-25
---

# Phase 6 Plan 12: Docs Site Coverage + Mintlify Verification Summary

**Generated MCP + webhook references committed, coverage audit proves 13/13 tools and 61/61 events documented with zero gaps, drift detection wired via `make docs-check`, and Mintlify preview human-verified.**

## Performance

- **Duration:** ~25 min (Task 1 automated work; Task 2 was a human-verify checkpoint)
- **Started:** 2026-04-25T15:20:00Z (approx)
- **Completed:** 2026-04-25T15:50:00Z (approx, post human-verify approval)
- **Tasks:** 2 (1 auto, 1 human-verify checkpoint)
- **Files modified:** 4 (3 docs/audit + 1 Makefile)

## Accomplishments

- Ran `cmd/docs all` end-to-end and committed the generated `docs/mcp-reference.mdx` + `docs/webhooks-reference.mdx` so Mintlify (which cannot execute Go) ingests them directly.
- Authored `06-COVERAGE-AUDIT.md` mapping every entry in `mcp/tools.go` (13 tools) and every `EventType` constant in `webhook/events.go` (61 events) to the generated reference and to its golden fixture. **Zero ❌ markers.**
- Verified all 12 navigation slugs in `docs/docs.json` resolve to backing `.mdx` files.
- Hardened Makefile: `docs-mcp` and `docs-webhooks` now run `go vet` first (Pitfall 4 — surfaces AST errors as vet diagnostics, not generator stack traces); added new `docs-check` target that regenerates to a temp dir and diffs, giving CI a drift gate for the day someone adds a tool/event without re-running `make docs`.
- Closed Phase 6's docs requirements (DOCS-03 / DOCS-04 / DOCS-05) and INTEG-08.
- Mintlify preview human-verified by user — both tabs render, every tool + event entry resolves, quickstart fits the ROADMAP SC#4 <15min budget.

## Task Commits

1. **Task 1: Run generators, commit outputs, harden Makefile, produce coverage audit** — `74ed1df` (build)
   - Note: generated MDX files were already committed earlier as part of plans 06-08 (`1897731`) and 06-09 (`c2c9f33`); Task 1 verified them fresh via `make docs-check` and added the Makefile hardening + audit. Audit lives under `.planning/` (gitignored) and is committed to local-only history via `git add -f` in the metadata commit below.
2. **Task 2: Human-verify Mintlify site renders correctly** — APPROVED by user (no commit; checkpoint gate)

**Plan metadata:** see final `docs(06-12): complete docs site coverage + human-verify checkpoint` commit (this SUMMARY + audit).

## Files Created/Modified

- `docs/mcp-reference.mdx` — generated MCP tool reference (13 tools, with embedded examples from `integration/testdata/mcp/`); committed in plan 06-08, regenerated and verified clean here
- `docs/webhooks-reference.mdx` — generated webhook event reference (61 events grouped by category, with category-level example JSON from `integration/testdata/webhooks/`); committed in plan 06-09, regenerated and verified clean here
- `.planning/phases/06-integration-suite-docs-overhaul/06-COVERAGE-AUDIT.md` — phase-closing coverage matrix + Phase 6 requirement closure table
- `Makefile` — `docs-mcp` / `docs-webhooks` gain `go vet` prereq; new `docs-check` drift target

## Decisions Made

- **Commit generated MDX:** Mintlify hosts the docs and does not run Go, so the generators' output must be in-tree. Drift between source-of-truth (`mcp/tools.go`, `webhook/events.go`) and committed MDX is gated by `make docs-check` rather than by a build-time generator step.
- **Category-level webhook example coverage:** Plan 06-05 deliberately ships representative scenario goldens (one per category, e.g. `connection/connected.json`) rather than per-event fixtures. The audit reflects that: 31/61 events get a per-event `### Example` block from a matching golden, and the remaining 30 fall back to the category's representative example. Marking those 30 ❌ would have misrepresented design intent. See deferred-items.md #3.
- **CI gating deferred:** Per CONTEXT D-13 / roadmap Out of Scope, integration suite stays manual-only this phase. INTEG-08 closes by verifying `integration/README.md` self-sufficiency rather than by wiring CI; CI gating moves to V2-CI-01 / V2-CI-02.

## Deviations from Plan

None - plan executed exactly as written. Generators ran clean, audit produced zero ❌ markers, navigation slugs all resolved, and `make docs-check` exited 0 on first run.

## Issues Encountered

None.

## User Setup Required

Mintlify dashboard connection (one-time) — described in plan frontmatter `user_setup`. The user verified preview locally via `mintlify dev`; production deploy via the Mintlify GitHub app is optional and tracked separately.

## Phase 6 Status

This is the final plan in phase 06-integration-suite-docs-overhaul. With Task 2 approved:

- All 4 plan-level requirements (DOCS-03, DOCS-04, DOCS-05, INTEG-08) closed.
- All 13 phase-level requirements satisfied per the audit's closure matrix.
- Phase is feature-complete; orchestrator will produce `06-PHASE-SUMMARY.md`.

## Next Phase Readiness

- Docs site is ready for production deploy via Mintlify GitHub app.
- Drift gate (`make docs-check`) is ready to be added to CI when v2 work begins.
- Per-event scenario goldens (deferred-items.md #3) await V2-CI-01 (credentialed integration runner) before they become economical to maintain.

## Self-Check: PASSED

- `docs/mcp-reference.mdx` — FOUND (committed in `1897731`, verified fresh via `make docs-check`)
- `docs/webhooks-reference.mdx` — FOUND (committed in `c2c9f33`, verified fresh via `make docs-check`)
- `.planning/phases/06-integration-suite-docs-overhaul/06-COVERAGE-AUDIT.md` — FOUND (local; gitignored under `.planning/`, force-added in metadata commit)
- `Makefile` docs hardening — FOUND in commit `74ed1df`
- Task 1 commit `74ed1df` — FOUND in `git log`

---
*Phase: 06-integration-suite-docs-overhaul*
*Completed: 2026-04-25*
