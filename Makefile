# Makefile — whatsapp-mcp developer commands (INFRA-02)
# Mirrors CI commands so `make <target>` locally == CI step.
# GNU Make 3.81 compatible (macOS default) — no .ONESHELL:, no 4.x-only features.

.PHONY: build test lint lint-full run fmt vet tidy migrate generate clean fresh help docs docs-mcp docs-webhooks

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
docs-mcp:
	$(GO) run ./cmd/docs mcp

docs-webhooks:
	$(GO) run ./cmd/docs webhooks

docs: docs-mcp docs-webhooks
