# Makefile — whatsapp-mcp developer commands (INFRA-02)
# Mirrors CI commands so `make <target>` locally == CI step.
# GNU Make 3.81 compatible (macOS default) — no .ONESHELL:, no 4.x-only features.

.PHONY: build test lint lint-full run fmt vet tidy migrate generate clean fresh help docs docs-mcp docs-webhooks docs-check

BINARY := whatsapp-mcp
GO ?= go

help:
	@echo "Targets:"
	@echo "  build       Build the server binary ($(BINARY))"
	@echo "  test        Run all unit tests with -race"
	@echo "  lint        Run golangci-lint incremental gate (new code vs origin/main)"
	@echo "  lint-full   Run golangci-lint on entire repo (maintainer inspection)"
	@echo "  run         Run the server (go run .)"
	@echo "  fmt         Format Go source"
	@echo "  vet         Run go vet"
	@echo "  tidy        Run go mod tidy"
	@echo "  migrate     Run migration CLI (cmd/migrate)"
	@echo "  generate    Run sqlc across all domain configs"
	@echo "  clean       Remove local data dir, QR image, and built binary"
	@echo "  fresh       clean + build + run (re-pair from scratch)"

# INFRA-02 required targets

build:
	$(GO) build -trimpath -ldflags="-s -w" -o $(BINARY) .

test:
	$(GO) test -race -count=1 ./...

lint:
	golangci-lint run --new-from-rev=origin/main

lint-full:
	golangci-lint run

run:
	$(GO) run .

fmt:
	$(GO) fmt ./...

vet:
	$(GO) vet ./...

tidy:
	$(GO) mod tidy

migrate:
	$(GO) run ./cmd/migrate

# Runs sqlc across both domain configs. Requires sqlc CLI in PATH:
#   go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.0
generate:
	@for domain in messaging webhooks; do \
		echo "Generating sqlc code for $$domain..."; \
		sqlc generate -f storage/$$domain/sql/sqlc.yaml || exit 1; \
	done
	@echo "sqlc generation complete"

clean:
	rm -rf ./data ./qr.png $(BINARY)

fresh: clean build
	./$(BINARY)

# DOCS-03 / DOCS-04: generate Mintlify MDX reference docs from source of truth.
# `go vet` runs first per Pitfall 4 (plan 06-12) — the generator parses the
# package AST, so any vet-level breakage in the source surfaces as a confusing
# generator error rather than a clear vet diagnostic. Vetting first turns
# silent generator failures into actionable compile/vet output.
docs-mcp:
	$(GO) vet ./mcp/...
	$(GO) run ./cmd/docs mcp

docs-webhooks:
	$(GO) vet ./webhook/...
	$(GO) run ./cmd/docs webhooks

docs: docs-mcp docs-webhooks

# docs-check: regenerate to a temp copy and diff against the committed MDX.
# CI hook to catch drift between source (mcp/tools.go, webhook/events.go,
# webhook/payloads_*.go) and the committed reference files. Mintlify ingests
# the committed MDX directly (it doesn't run Go), so any drift between source
# and committed output is invisible to readers until this check fails.
docs-check:
	@set -e; \
	tmp=$$(mktemp -d); \
	cp docs/mcp-reference.mdx $$tmp/mcp.mdx.committed; \
	cp docs/webhooks-reference.mdx $$tmp/webhooks.mdx.committed; \
	$(GO) run ./cmd/docs all >/dev/null; \
	if ! diff -u $$tmp/mcp.mdx.committed docs/mcp-reference.mdx; then \
		echo "docs/mcp-reference.mdx is stale; run: make docs-mcp" >&2; \
		mv $$tmp/mcp.mdx.committed docs/mcp-reference.mdx; \
		mv $$tmp/webhooks.mdx.committed docs/webhooks-reference.mdx; \
		exit 1; \
	fi; \
	if ! diff -u $$tmp/webhooks.mdx.committed docs/webhooks-reference.mdx; then \
		echo "docs/webhooks-reference.mdx is stale; run: make docs-webhooks" >&2; \
		mv $$tmp/webhooks.mdx.committed docs/webhooks-reference.mdx; \
		exit 1; \
	fi; \
	rm -rf $$tmp
