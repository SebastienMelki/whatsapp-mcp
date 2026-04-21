# External Integrations

**Analysis Date:** 2026-04-21

## APIs & External Services

**WhatsApp:**
- WhatsApp Web - Messaging platform integration
  - SDK/Client: `go.mau.fi/whatsmeow` (reverse-engineered, unofficial protocol)
  - Auth: QR code-based authentication (scanned on first login)
  - Protocol: WhatsApp Web protocol via reverse-engineering (undocumented, uses Signal encryption)
  - Connection: Real-time WebSocket connection to WhatsApp servers
  - Scope: Full chat access, message sending, media download, real-time sync

## Data Storage

**Databases:**
- SQLite (Local File-Based)
  - Storage path: `data/messages.db`
  - Connection: `modernc.org/sqlite` driver with connection string in `storage/db.go`
  - Pragmas: foreign keys enabled, WAL mode, 5000ms busy timeout
  - Schema managed via migrations in `storage/migrations/`
  - Tables: messages, media_metadata, chats, push_names, webhook_registrations, webhook_deliveries
  - No remote database dependency - fully local

**File Storage:**
- Local filesystem only
  - WhatsApp session data: `data/` directory (device identifiers, encryption keys)
  - Downloaded media: `data/media/` directory with per-message subdirectories
  - QR codes: `qr.png` (temporary, regenerated on login)
  - Logs: `data/whatsapp.log`

**Caching:**
- None - Real-time data streamed from SQLite

## Authentication & Identity

**Auth Provider:**
- WhatsApp Web (unofficial, self-managed)
  - Implementation: QR code scanning for initial authentication
  - Session persistence: Stored in `data/` directory (managed by whatsmeow)
  - Multi-device support: One device registration per server instance
  - Token management: Automatic via WhatsApp Web protocol

**API Authentication (MCP Server):**
- Custom API Key in URL path
  - Key location: Environment variable `MCP_API_KEY`
  - Auth method: URL path parameter (`/mcp/{apiKey}/...`)
  - Implementation: `main.go` lines 197-217 (path-based validation)
  - Default (insecure): "change-me-in-production"
  - Webhook delivery: API key required via `Authorization` header

## Webhook System

**Outgoing Webhooks:**
- Message event delivery to external services
  - Configuration: Environment variable `WEBHOOK_URL` (optional)
  - Manager: `webhook.WebhookManager` in `webhook/webhook.go`
  - Event types: "message" (on new message arrival)
  - Payload: JSON with message details and metadata
  - Delivery: HTTP POST with retry logic
  - Max retries: `WEBHOOK_MAX_RETRIES` (default: 3)
  - Retry backoff: [0s, 5s, 15s] (hardcoded in `webhook/config.go`)
  - Timeout: `WEBHOOK_TIMEOUT_SECONDS` (default: 10)
  - Concurrency: `WEBHOOK_WORKER_POOL_SIZE` workers (default: 3)
  - Persistence: Delivery attempts logged to `webhook_deliveries` table
  - Upsert behavior: `system:primary` webhook auto-updates on restart if `WEBHOOK_URL` changes

**Incoming Webhooks:**
- Management API endpoints
  - `POST /api/webhooks` - Register webhook (requires API key)
  - `GET /api/webhooks` - List webhooks (requires API key)
  - `PUT /api/webhooks/{id}` - Update webhook (requires API key)
  - `DELETE /api/webhooks/{id}` - Unregister webhook (requires API key)
  - Auth: Validated in `webhook/handler.go` via `Authorization: Bearer {API_KEY}` header

**Webhook Storage:**
- Database tables:
  - `webhook_registrations` - URL, status, event types, timestamps
  - `webhook_deliveries` - Delivery attempts, status codes, errors, retry counts
- Indexes: Active webhooks lookup, delivery payload tracking

## MCP Protocol Integration

**Model Context Protocol:**
- Protocol: MCP v2024-11 (via `github.com/mark3labs/mcp-go`)
- Server implementation: `mcp/server.go` (MCPServer struct)
- Endpoint: HTTP at `/mcp/{apiKey}` (streamable transport)
- Capabilities: Tools, Prompts, Resources (all enabled)
- Server instructions: Embedded in `mcp/server.go` line 28-34

**Tools Exposed (7 total):**
- `list_chats` - List all conversations
- `get_chat_messages` - Get messages from specific chat
- `search_messages` - Full-text search across all chats
- `find_chat` - Locate chat by name (fuzzy search)
- `send_message` - Send WhatsApp message
- `load_more_messages` - Fetch older history on-demand
- `get_my_info` - Get user profile information

**Prompts Exposed (4 total):**
- `search_person_messages` - Find messages from specific person
- `get_context_about_person` - Comprehensive person analysis
- `analyze_conversation` - Summarize chat activity
- `search_keyword` - Search for topics/keywords

**Resources Exposed (4 total):**
- Cross-Chat Search Guide
- Workflow Guide
- JID Format Guide
- Search Patterns Guide

**Implementation:**
- Tool handlers: `mcp/handlers.go` (16KB, tool execution logic)
- Prompt definitions: `mcp/prompts.go`
- Resource definitions: `mcp/resources.go` (26KB, guides and documentation)
- Tool interface: Via `mcp-go` server's tool registration

## HTTP & API Endpoints

**Public Endpoints:**
- `GET /health` - Health check (returns 200 if WhatsApp connected, 503 if offline)
- `POST /mcp/{apiKey}` - MCP protocol endpoint (JSON-RPC)
- `GET /mcp/{apiKey}` - MCP protocol endpoint (JSON-RPC)

**Webhook Management API:**
- `GET /api/webhooks` - List registered webhooks (API key required)
- `POST /api/webhooks` - Create webhook (API key required)
- `PUT /api/webhooks/{id}` - Update webhook (API key required)
- `DELETE /api/webhooks/{id}` - Delete webhook (API key required)
- Auth: `Authorization: Bearer {API_KEY}` header
- Handler: `webhook.Handler` in `webhook/handler.go`

**Server Configuration:**
- Listen address: `0.0.0.0:{MCP_PORT}` (all interfaces)
- Default port: 8080
- Graceful shutdown: 5 second timeout
- Handler routing: `http.ServeMux` in `main.go`

## Monitoring & Observability

**Error Tracking:**
- None (no external error tracking service)
- Errors logged to `data/whatsapp.log` and stdout

**Logs:**
- WhatsApp client: `data/whatsapp.log` (file + stdout, level configurable)
- Application: stdout (structured logging via log package)
- Log levels: DEBUG, INFO, WARN, ERROR (set via `LOG_LEVEL` env var)
- Log rotation: Not implemented (single file)

**Health Checks:**
- HTTP endpoint: `GET /health`
- Docker healthcheck: Configured in `docker-compose.yml`
  - Interval: 30s
  - Timeout: 10s
  - Retries: 3
  - Start period: 40s

## Timezone & Internationalization

**Timezone Support:**
- Configured via `TIMEZONE` environment variable
- Default: UTC
- Implementation: `time.LoadLocation()` in `main.go` line 85
- Applied to: Message timestamp formatting in responses

## No External Integrations For

- **Cloud storage** - Only local filesystem
- **CDN** - No media CDN, files served from local storage only
- **Search engines** - Only SQLite full-text search
- **Analytics** - None
- **APM/Monitoring** - None (health check only)
- **Message queues** - Webhook delivery queued in memory (not persisted)
- **Cache services** - None (in-memory/SQLite only)
- **AI/LLM services** - MCP server IS the integration point for external AI

---

*Integration audit: 2026-04-21*
