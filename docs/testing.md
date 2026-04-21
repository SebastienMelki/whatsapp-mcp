# Testing Guide

This document captures the project's testing philosophy and the specific
conventions every test file must follow. It's the canonical reference for
contributors adding tests to `whatsapp-mcp`.

## Framework

| Property | Value |
|----------|-------|
| Test runner | Go standard `testing` package |
| Assertions | `github.com/stretchr/testify` v1.11.1 (`assert` + `require` packages only) |
| Test style | Plain `TestXxx(t *testing.T)` functions + table-driven subtests |
| Race detection | **Required** — every test runs under `go test -race` via `make test` |
| Test cache | Disabled (`-count=1` flag) — catches flaky tests earlier |

## What We Don't Use

The project deliberately avoids these tools:

- **testify suites (`suite.Suite`).** Plain `TestXxx` + table-driven subtests
  are Go-idiomatic and easier to search/navigate. Mixing styles produces
  inconsistent test UX.
- **mockery / gomock / pegomock.** All mocks in this repo are handwritten.
  This keeps test dependencies small, diffs readable by upstream reviewers,
  and avoids generator-drift bugs. Exception policy: `mockery` may be
  introduced for interfaces larger than ~10 methods (see Phase 3 when the
  domain `WhatsAppClient` interface lands — revisited there).
- **`ginkgo` / `gocheck` / any BDD framework.** Same reason as suites:
  non-idiomatic, hinders search.

## Table-Driven Test Pattern

Every test covering more than one input case uses the table-driven shape:

```go
package webhook

import (
    "testing"

    "github.com/stretchr/testify/assert"
)

func TestContains(t *testing.T) {
    tests := []struct {
        name  string
        slice []string
        item  string
        want  bool
    }{
        {"empty slice", []string{}, "a", false},
        {"found", []string{"a", "b", "c"}, "b", true},
        {"not found", []string{"a", "b"}, "z", false},
        {"single element match", []string{"msg"}, "msg", true},
    }
    for _, tc := range tests {
        t.Run(tc.name, func(t *testing.T) {
            got := contains(tc.slice, tc.item)
            assert.Equal(t, tc.want, got)
        })
    }
}
```

Rules:

- Outer function is `TestXxx(t *testing.T)` with no receiver — no testify suites
- Cases live in an anonymous struct slice with a `name` field for the subtest
- Each subtest runs via `t.Run(tc.name, func(t *testing.T) { ... })`
- `assert.*` for soft failures that should continue; `require.*` for
  preconditions whose failure invalidates the rest of the test body

## Mock Strategy — Handwritten Only

Phase 1 has **no domain interface** (`WhatsAppClient`) yet — that's Phase 3.
For Phase 1, mocks target small, narrow interfaces that already exist in
the codebase (e.g., `webhook.Logger`). Every mock is handwritten in the test
file alongside the test that uses it:

```go
// webhook/webhook_test.go

type stubLogger struct {
    lines []string
}

func (s *stubLogger) Printf(format string, v ...any) {
    s.lines = append(s.lines, fmt.Sprintf(format, v...))
}

func (s *stubLogger) Println(v ...any) {
    s.lines = append(s.lines, fmt.Sprint(v...))
}
```

Guidelines:

- Name stubs `stubXxx` or `fakeXxx`, never `mockXxx` (avoids confusion with
  generated mocks from tools we don't use)
- Keep the stub in the same `_test.go` file as the test that needs it (or
  promote to a `testdoubles_test.go` file if shared across multiple tests
  in the same package)
- Stubs must implement the full interface — do not partial-implement and
  assume test coverage excuses missing methods

## Real In-Memory SQLite — Not Mocked DB

For storage-layer tests (Phase 2): use `modernc.org/sqlite` with the DSN
`":memory:"`. Migrations run at test setup. This is NON-NEGOTIABLE per
`CLAUDE.md` §Testing — mocked DBs miss migration, schema, and query bugs
that only surface against the real driver.

Phase 1 writes no storage tests. The webhook race-fix test in Plan 05
uses an in-memory `*storage.WebhookStore`; the history-sync test in Plan
06 does not touch storage.

## Running Tests

| Command | What it does |
|---------|--------------|
| `make test` | Runs `go test -race -count=1 ./...` across the whole repo |
| `go test -race -count=1 -run TestContains ./webhook/...` | Runs a single test |
| `go test -race -v ./webhook/...` | Verbose output for one package |

CI runs `make test` per `.github/workflows/ci.yml` (see Plan 03); a green
CI run means no race detector reports AND all tests pass on both Linux
and macOS runners.

## Integration Tests

Out of scope for Phase 1. Phase 6 introduces a separate `integration/`
sub-module with its own `go.mod` and a `//go:build integration` build tag;
those tests require a real WhatsApp test number and never run in CI. See
`CLAUDE.md` §Testing for the Phase 6 contract.

## References

- `CLAUDE.md` §Testing — authoritative testing contract for the whole project
- `.planning/codebase/CONVENTIONS.md` §Testing — naming, import-group ordering
- `.planning/phases/01-infrastructure-foundations/01-CONTEXT.md` §TEST-02 — scope
  for Phase 1's mock strategy
