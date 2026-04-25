# whatsapp-mcp

[![Go Version](https://img.shields.io/badge/Go-1.25%2B-00ADD8?style=flat&logo=go)](https://go.dev/)
[![MCP Protocol](https://img.shields.io/badge/MCP-Compatible-7C3AED?style=flat)](https://modelcontextprotocol.io)
[![Docker](https://img.shields.io/badge/Docker-Ready-2496ED?style=flat&logo=docker&logoColor=white)](https://www.docker.com/)
[![License: GPL v3](https://img.shields.io/badge/License-GPLv3-blue.svg?style=flat)](LICENSE)

A Go-based Model Context Protocol (MCP) server that gives AI assistants
programmatic access to your WhatsApp account — read messages, send
messages, subscribe to events over webhooks.

> Full documentation: **https://whatsapp-mcp.mintlify.app** (or `docs/` in this repo)

## Quick taste

```bash
# With Docker
docker run -d \
  --name whatsapp-mcp \
  -v $(pwd)/data:/data \
  -p 8080:8080 \
  ghcr.io/sebastienmelki/whatsapp-mcp:latest

# Scan the QR code that appears in the logs
docker logs -f whatsapp-mcp
```

Open `http://localhost:8080/healthz` — if it returns `ok`, you're running.

## Build from source

```bash
git clone https://github.com/SebastienMelki/whatsapp-mcp
cd whatsapp-mcp
make build
./whatsapp-mcp       # scan QR on first run
```

Requires Go 1.25.5. See the [Quickstart](https://whatsapp-mcp.mintlify.app/quickstart) for env file setup.

## What you get

- Every WhatsApp message type + event category exposed over MCP tools and typed webhooks
- SQLite storage with migrations
- HMAC-signed webhooks with SSRF protection
- Integration suite for behavioral testing against your own WhatsApp number

## Where to go next

- **[Full docs](https://whatsapp-mcp.mintlify.app)** — MCP tool reference, webhook events, deployment, contributing
- **[Architecture](https://whatsapp-mcp.mintlify.app/architecture)** — module layout, interfaces, data flow
- **[Integration suite](https://whatsapp-mcp.mintlify.app/integration-suite)** — verify end-to-end against your test number
- **[Contributing](https://whatsapp-mcp.mintlify.app/contributing)** — local dev, PR workflow

## Disclaimer

This project is **not affiliated with WhatsApp or Meta**. It uses the
unofficial WhatsApp Web protocol via the
[whatsmeow](https://github.com/tulir/whatsmeow) library. WhatsApp may change
the protocol at any time, and using unofficial APIs may violate WhatsApp's
Terms of Service. Provided as-is with no warranties.

## License

GPL v3 — see [LICENSE](LICENSE).
