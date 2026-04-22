# whatsapp-mcp

A Go-based Model Context Protocol (MCP) server exposing WhatsApp data and messaging operations to MCP clients via HTTP, backed by SQLite storage, a webhook delivery system, and a whatsmeow-based WhatsApp client adapter.

## Stack

- **Language:** Go 1.25.5
- **WhatsApp client:** `go.mau.fi/whatsmeow` (reverse-engineered WhatsApp Web protocol)
- **MCP framework:** `github.com/mark3labs/mcp-go`
- **Database:** SQLite via `modernc.org/sqlite` (pure Go, no CGO at runtime)
- **HTTP:** `net/http` stdlib
- **Config:** environment variables via `github.com/joho/godotenv`

## Layout

- `mcp/` — MCP server (tools, prompts, resources, handlers)
- `whatsapp/` — WhatsApp client, event handlers, media, logging
  - `whatsapp/adapter/whatsmeow/` — (target) whatsmeow-backed adapter implementing the domain-shaped `WhatsAppClient` interface
- `storage/` — SQLite stores, migrations, (target) sqlc-generated queries
- `webhook/` — webhook manager, delivery, retry, CRUD API
- `config/`, `paths/` — env loading, data directory management
- `cmd/migrate/` — migration CLI tool
- `integration/` — (target) separate module with real-WhatsApp integration tests

## Conventions

### Upstream-friendly changes

Every change must be shape-able as a clean PR to the upstream project — focused, neutral-toned, one concern at a time. Avoid:

- Mixing refactors with feature work in the same commit/PR
- Introducing dependencies that aren't clearly justified
- Style/whitespace-only diffs in unrelated files
- Fork-specific branding, secrets, or config in shared code

### WhatsApp library isolation

`go.mau.fi/whatsmeow` is imported **only** by the whatsmeow adapter package. All other packages depend on the domain-shaped `WhatsAppClient` interface defined in `whatsapp/`. A grep for `go.mau.fi/whatsmeow` outside the adapter should return zero hits.

Tests mock the domain interface, never whatsmeow.

### Storage boundary

Upper layers depend on per-domain repository interfaces (`messaging.Repository`, `webhooks.Repository`), not on `*sql.DB` or sqlc-generated types. Dynamic runtime-filtered queries are an explicit, documented exception kept as hand-written `database/sql` behind the interface in `storage/messaging/dynamic.go`.

sqlc reads `storage/migrations/` directly. The custom `Migrator` (with SHA-256 checksum validation on applied migrations) is unaffected — sqlc only reads migration files, never rewrites them. No `make schema` target; no derived `schema.sql`.

### Webhooks

`webhook.EventType` is a typed string in `category.action` form. Filter semantics are **prefix-match**: a consumer registered with `"message"` receives all `message.*` events. Adding a new event type without preserving prefix semantics is a backward-compatibility break.

Webhook URL validation blocks SSRF targets. Delivery payloads are HMAC-signed per webhook.

### Testing

- Unit tests use `testify` assertions with plain `TestXxx` + table-driven subtests (no testify suites).
- Storage tests use real in-memory SQLite (`:memory:`), not a mocked DB — migrations run at test setup.
- WhatsApp layer tests use `MockWhatsAppClient` (handwritten mock of the domain interface).
- `go test -race ./...` must be clean. Integration tests live in the `integration/` sub-module behind `//go:build integration` and require credentials.

### CI / release

- GitHub Actions workflows use only `GITHUB_TOKEN` — no fork-specific secrets.
- `golangci-lint` v2 gates new code via `--new-from-rev`; brownfield lint debt is reported but non-blocking.
- Tagged `v*` pushes trigger `goreleaser` for binaries + GHCR Docker image.

## Running locally

```bash
# First-time setup
make build
./whatsapp-mcp    # scan QR code to log in

# Development loop
make lint
make test
make run
```

## Planning

Project planning artifacts (requirements, roadmap, phase plans, research) live under `.planning/` and are **gitignored** — local-only. They're managed via the GSD (Get Shit Done) workflow (`/gsd-*` commands). Always check `.planning/STATE.md` for current phase status if working across sessions.
