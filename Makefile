# Makefile — whatsapp-mcp developer commands (INFRA-02)
# Mirrors CI commands so `make <target>` locally == CI step.
# GNU Make 3.81 compatible (macOS default) — no .ONESHELL:, no 4.x-only features.

.PHONY: build test lint lint-full run fmt vet tidy migrate schema generate help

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
	@echo "  schema      [Phase 2 stub] Derive schema.sql from applied migrations"
	@echo "  generate    [Phase 2 stub] Run sqlc generate"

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

# STUB — Phase 1 only; Phase 2 (STORAGE-03) replaces with real sqlc schema derivation
schema:
	@echo "stub: 'make schema' will be implemented in Phase 2 (STORAGE-03)"
	@exit 0

# STUB — Phase 1 only; Phase 2 (STORAGE-02) replaces with real sqlc generate
generate:
	@echo "stub: 'make generate' will be implemented in Phase 2 (STORAGE-02)"
	@exit 0
