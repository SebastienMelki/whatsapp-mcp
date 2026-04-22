---
phase: 01-infrastructure-foundations
plan: 07
subsystem: storage/messaging
tags: [go, lint, errcheck, wrapcheck, storage, upstream-pr]
dependency_graph:
  requires: []
  provides: [errcheck-clean-dynamic-go, wrapcheck-clean-dynamic-go, wrapcheck-clean-repository-go]
  affects: [storage/messaging/dynamic.go, storage/messaging/repository.go]
tech_stack:
  added: []
  patterns: [explicit-error-discard, fmt.Errorf-boundary-wrapping]
key_files:
  created: []
  modified:
    - storage/messaging/dynamic.go
    - storage/messaging/repository.go
decisions:
  - "Used defer func() { _ = rows.Close() }() (anonymous-func discard) rather than //nolint:errcheck — self-documenting and upstream-PR-friendly"
  - "rows.Err() and tx.Commit() wrapped with fmt.Errorf at package boundary using messaging: <verb>: %w shape to match existing style"
  - "No behavior change: return nil as slice value on rows.Err() error, consistent with repository.go pattern"
metrics:
  duration: "~4 minutes"
  completed: "2026-04-22T09:06:57Z"
  tasks_completed: 3
  tasks_total: 3
  files_modified: 2
---

# Phase 01 Plan 07: Storage errcheck + wrapcheck Summary

Resolved 7 new-code lint findings in `storage/messaging/dynamic.go` and `storage/messaging/repository.go` so `golangci-lint run --new-from-rev=origin/main` clears both files. Tightens error-handling at the storage boundary with no behavior change and no public interface drift.

## Tasks Completed

| Task | Name | Commit | Files |
|------|------|--------|-------|
| 1 | Fix errcheck defer rows.Close() in dynamic.go | 5a1343f | storage/messaging/dynamic.go |
| 2 | Fix wrapcheck rows.Err() in dynamic.go | 5a1343f | storage/messaging/dynamic.go |
| 3 | Fix wrapcheck tx.Commit() in repository.go | 5a1343f | storage/messaging/repository.go |

All three tasks were committed atomically in a single upstream-PR-shaped commit.

## Final Line Numbers for All 7 Edits

| Edit | File | Line | Pattern |
|------|------|------|---------|
| errcheck rows.Close() #1 | dynamic.go | 66 | `defer func() { _ = rows.Close() }()` |
| errcheck rows.Close() #2 | dynamic.go | 122 | `defer func() { _ = rows.Close() }()` |
| errcheck rows.Close() #3 | dynamic.go | 159 | `defer func() { _ = rows.Close() }()` |
| wrapcheck rows.Err() #1 | dynamic.go | 183 | `fmt.Errorf("messaging: iterate chats: %w", err)` |
| wrapcheck rows.Err() #2 | dynamic.go | 245 | `fmt.Errorf("messaging: iterate messages with names: %w", err)` |
| wrapcheck tx.Commit() #1 | repository.go | 309 | `fmt.Errorf("messaging: commit bulk messages: %w", err)` |
| wrapcheck tx.Commit() #2 | repository.go | 528 | `fmt.Errorf("messaging: commit bulk push names: %w", err)` |

Line numbers drifted slightly from plan estimates (182→183, 241→245, 308→309, 524→528) due to the rows.Err wrapping expanding lines by 3 each.

## Additional tx.Commit() Check

`grep -n 'return tx.Commit()' storage/messaging/repository.go` returned zero results — confirming no other bare `tx.Commit()` instances existed (new or brownfield) beyond the two documented findings. No extra fixes required.

## Repository Interface Verification

`git diff origin/main -- storage/messaging/messaging.go` produced no output — the `Repository` interface file is completely untouched. The 22 `func (r *repository)` method count in `repository.go` is unchanged from before this plan.

Function names in the plan (`SaveMessagesBulk`, `SavePushNamesBulk`) did not match actual names (`SaveBulk`, `SavePushNames`) — the fix was applied to the correct actual functions containing `return tx.Commit()` at lines 308 and 524.

## Deviations from Plan

None — plan executed exactly as written. The only note is that function names referenced in the plan (`SaveMessagesBulk`, `SavePushNamesBulk`) differed from actual names (`SaveBulk`, `SavePushNames`), but the fix locations were unambiguous from the `return tx.Commit()` grep.

## Verification Results

- `golangci-lint run --new-from-rev=origin/main storage/messaging/dynamic.go storage/messaging/repository.go` → `0 issues.`
- `go build ./...` → exit 0
- `go test -race ./storage/messaging/...` → `ok whatsapp-mcp/storage/messaging 2.126s`
- Zero bare `defer rows.Close()` remain in dynamic.go
- Zero bare `return tx.Commit()` remain in repository.go
- Public `Repository` interface signatures untouched

## Known Stubs

None.

## Threat Flags

None — changes are restricted to error-handling paths in two internal storage files. No new network endpoints, auth paths, file access patterns, or schema changes introduced.

## Self-Check: PASSED

- storage/messaging/dynamic.go — modified and committed at 5a1343f
- storage/messaging/repository.go — modified and committed at 5a1343f
- Commit 5a1343f verified in git log
