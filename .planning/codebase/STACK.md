# Technology Stack

**Analysis Date:** 2026-04-21

## Languages

**Primary:**
- Go 1.25.5 - Core application (server, WhatsApp client integration, MCP server)

## Runtime

**Environment:**
- Go 1.25.5 - Native compilation to binary, single executable deployment

**Package Manager:**
- Go Modules
- Lockfile: `go.sum` (present)

## Frameworks

**Core:**
- `github.com/mark3labs/mcp-go v0.43.2` - Model Context Protocol server implementation
- `go.mau.fi/whatsmeow v0.0.0-20251217143725-11cf47c62d32` - WhatsApp Web client library (reverse-engineered protocol)

**HTTP Server:**
- Go standard library `net/http` - HTTP server for MCP endpoint and webhooks

**Logging:**
- `go.mau.fi/whatsmeow/util/log` - WhatsApp library's logging system
- Go standard library `log` - General application logging

**Code Generation:**
- `google.golang.org/protobuf v1.36.11` - Protocol buffers (used by whatsmeow for message serialization)

## Key Dependencies

**Critical:**
- `go.mau.fi/whatsmeow` - WhatsApp protocol implementation (reverse-engineered, unofficial API)
  - Handles WhatsApp Web client authentication, message syncing, real-time events
  - Dependency chain: Signal protocol (encryption), protobuf (serialization)
- `modernc.org/sqlite v1.42.2` - SQLite database driver (pure Go implementation, no CGO dependency issues in deployed binary)

**Utilities:**
- `github.com/google/uuid v1.6.0` - UUID generation for webhook and message identifiers
- `github.com/joho/godotenv v1.5.1` - Environment variable loading from `.env` files
- `github.com/mdp/qrterminal/v3 v3.2.1` - Terminal QR code rendering for WhatsApp login
- `github.com/skip2/go-qrcode v0.0.0-20200617195104-da1b6568686e` - QR code generation (saved to `qr.png`)

**Crypto & Protocol:**
- `filippo.io/edwards25519 v1.1.0` - Elliptic curve cryptography (Signal protocol dependency)
- `golang.org/x/crypto v0.46.0` - Cryptographic primitives
- `go.mau.fi/libsignal v0.2.1` - Signal protocol for end-to-end encryption

**JSON & Data Processing:**
- `github.com/invopop/jsonschema v0.13.0` - JSON schema generation (MCP schema support)
- `github.com/buger/jsonparser v1.1.1` - JSON parsing
- `github.com/mailru/easyjson v0.9.1` - JSON marshaling optimizations
- `github.com/elliotchance/orderedmap/v3 v3.1.0` - Ordered map structures

**Networking:**
- `github.com/coder/websocket v1.8.14` - WebSocket support (whatsmeow dependency)
- `golang.org/x/net v0.48.0` - Network utilities

**Indirect Dependencies:**
- WhatsApp protocol utilities: `github.com/bahlo/generic-list-go`, `github.com/beeper/argo-go`, `github.com/vektah/gqlparser/v2`, `github.com/yosida95/uritemplate/v3`
- Logging: `github.com/rs/zerolog v1.34.0`, `github.com/mattn/go-colorable`, `github.com/mattn/go-isatty`
- SQLite support: `modernc.org/libc`, `modernc.org/mathutil`, `modernc.org/memory`, `github.com/remyoudompheng/bigfft`, `github.com/ncruces/go-strftime`

## Configuration

**Environment:**
Configuration via environment variables (loaded via `github.com/joho/godotenv` from `.env` file):

**MCP Server:**
- `MCP_API_KEY` - HTTP API authentication key (default: "change-me-in-production")
- `MCP_PORT` - HTTP server port (default: 8080)

**WhatsApp Client:**
- `LOG_LEVEL` - Log verbosity: DEBUG, INFO, WARN, ERROR (default: INFO)
- `TIMEZONE` - Timezone for message timestamps (default: UTC)

**Media Download:**
- `MEDIA_AUTO_DOWNLOAD_ENABLED` - Auto-download on message arrival (default: true)
- `MEDIA_AUTO_DOWNLOAD_FROM_HISTORY` - Download media from history sync (default: false)
- `MEDIA_AUTO_DOWNLOAD_MAX_SIZE_MB` - Max file size for auto-download (default: 10)
- `MEDIA_AUTO_DOWNLOAD_TYPES` - Media types to download: image, video, audio, document, sticker, ptt, gif (default: image,audio,sticker)

**Webhook System:**
- `WEBHOOK_URL` - Primary webhook URL for message events (optional, empty to disable)
- `WEBHOOK_MAX_RETRIES` - Delivery retry attempts (default: 3)
- `WEBHOOK_TIMEOUT_SECONDS` - HTTP request timeout (default: 10)
- `WEBHOOK_WORKER_POOL_SIZE` - Concurrent webhook delivery workers (default: 3)

**Build:**
- `CGO_ENABLED=1` - Required for SQLite compilation (set in Dockerfile)
- `GOOS=linux` - Target OS for Docker builds

## Data Storage

**Database:**
- SQLite (file-based, pure Go driver via `modernc.org/sqlite`)
- Location: `data/messages.db`
- Schema: 2 migrations managing messages, media metadata, chats, webhooks
- Pragmas: foreign_keys enabled, WAL mode, 5000ms busy timeout

**Session Storage:**
- WhatsApp session files stored in `data/` directory (managed by whatsmeow)
- Includes authentication tokens, device info, encryption keys

**Media Storage:**
- Downloaded media cached in `data/media/` directory
- Metadata tracked in database with download status

**Logs:**
- WhatsApp client logs: `data/whatsapp.log`
- Application logs: stdout and file

## Platform Requirements

**Development:**
- Go 1.25.5 or later
- gcc + musl-dev (for SQLite compilation)
- Unix-like shell environment

**Production:**
- Alpine Linux 3.23 (Docker image) or any Linux with libc
- ca-certificates, curl, sqlite, tzdata packages
- 8MB+ disk for SQLite database and media cache
- ~50-100MB RAM for typical operations

**Deployment:**
- Docker container (recommended)
- Standalone binary deployment supported
- HTTP port exposure (default 8080)
- Persistent volume for `data/` directory

---

*Stack analysis: 2026-04-21*
