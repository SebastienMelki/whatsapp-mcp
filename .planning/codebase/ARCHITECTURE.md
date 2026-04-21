# Architecture

**Analysis Date:** 2026-04-21

## Pattern Overview

**Overall:** Layered service architecture with Model Context Protocol (MCP) integration

**Key Characteristics:**
- Modular package-based design separating concerns
- MCP server as HTTP gateway exposing WhatsApp data and operations
- Event-driven architecture for real-time message synchronization
- SQLite persistence with migration-based schema management
- Webhook delivery system for external event notifications
- Clean separation between WhatsApp client interaction and MCP API exposure

## Layers

**HTTP/MCP Interface Layer:**
- Purpose: Expose WhatsApp data and operations through Model Context Protocol (MCP) standard
- Location: `mcp/` package
- Contains: MCP server initialization, tools, prompts, resources, handlers
- Depends on: WhatsApp client, storage layer, timezone utilities
- Used by: External MCP clients via HTTP endpoints

**WhatsApp Integration Layer:**
- Purpose: Manage WhatsApp Web connection, authentication, and event handling
- Location: `whatsapp/` package
- Contains: Client wrapper around whatsmeow library, event handlers, media management, logging
- Depends on: Storage layer, webhook manager, go.mau.fi/whatsmeow library
- Used by: MCP layer, webhook system, main application bootstrap

**Storage & Data Persistence Layer:**
- Purpose: Persist and query WhatsApp messages, chats, media, and metadata
- Location: `storage/` package
- Contains: SQLite database initialization, message/chat/media stores, migration system, webhook store
- Depends on: modernc.org/sqlite driver, paths utilities
- Used by: WhatsApp client (for saving events), MCP handlers (for querying), webhook system

**Webhook Delivery Layer:**
- Purpose: Queue and deliver webhook events to external HTTP endpoints with retry logic
- Location: `webhook/` package
- Contains: Webhook manager, HTTP delivery, retry logic, webhook registration and event storage
- Depends on: Storage layer for webhook registration persistence
- Used by: WhatsApp client (emits events)

**Utilities & Configuration:**
- Purpose: Provide cross-cutting functionality and configuration management
- Location: `config/` (env loading), `paths/` (data directories), `cmd/` (CLI tools)
- Contains: Environment variable parsing, data directory management, migration CLI tool
- Depends on: Go stdlib
- Used by: All layers during initialization and runtime

## Data Flow

**Message Reception Flow:**

1. WhatsApp Web pushes message event to whatsmeow library
2. Event handler in `whatsapp/handlers.go` receives event (Message, HistorySync, Contact, etc.)
3. Event is normalized and stored via `storage.MessageStore.SaveMessage()`
4. Media metadata extracted if present
5. Webhook manager emits message event to registered webhooks asynchronously
6. MCP clients query stored messages via tools (get_chat_messages, search_messages)

**Message Search & Retrieval Flow:**

1. MCP client calls search_messages() or get_chat_messages() tool
2. Handler in `mcp/handlers.go` validates parameters and converts timestamps
3. Query executed against SQLite database with pattern matching support (glob patterns for wildcard search)
4. Results enriched with current contact names and chat names from database views
5. Results formatted and returned to MCP client with timezone-aware timestamps

**Webhook Event Flow:**

1. WhatsApp client emits message event via `webhookManager.EmitMessageEvent()`
2. Webhook manager creates delivery task and adds to queue
3. Worker pool processes delivery tasks from queue concurrently
4. HTTP POST sent to registered webhook endpoint with event payload
5. On failure, task re-queued with exponential backoff (0s, 5s, 15s)
6. Event delivery persisted to database after successful delivery

**State Management:**

- **Messages**: Immutable once stored; searches query SQLite database
- **Chats**: Updated via contact/group info events; cached in database for fast display-name lookup
- **Push Names**: Updated via PushName events; represent current WhatsApp display names
- **Contact Names**: Updated via Contact events; represent locally saved contact names
- **Media**: Downloaded on-demand based on MediaConfig; stored in `data/media/` directory
- **History Sync**: Bulk message loads triggered on-demand or on startup; stored via SaveBulk transaction

## Key Abstractions

**WhatsApp Client (whatsapp.Client):**
- Purpose: Wraps whatsmeow.Client with application-specific behavior
- Examples: `whatsapp/client.go`, `whatsapp/handlers.go`, `whatsapp/media.go`
- Pattern: Facade pattern over whatsmeow library; manages event routing, media handling, logging

**Message Store (storage.MessageStore):**
- Purpose: Abstract database operations for message persistence and retrieval
- Examples: `storage/messages.go` (SaveMessage, SaveBulk, GetChatMessages, SearchMessages)
- Pattern: Repository pattern; provides query builders with pattern matching

**Webhook Manager (webhook.WebhookManager):**
- Purpose: Coordinate webhook registration and delivery with retry logic
- Examples: `webhook/webhook.go`, `webhook/delivery.go`
- Pattern: Event publisher with async worker pool for delivery

**MCP Server (mcp.MCPServer):**
- Purpose: Expose WhatsApp capabilities through MCP protocol
- Examples: `mcp/server.go`, `mcp/tools.go`, `mcp/prompts.go`, `mcp/resources.go`
- Pattern: Adapter pattern; translates MCP requests to storage queries and WhatsApp operations

## Entry Points

**main() function:**
- Location: `main.go`
- Triggers: Application startup
- Responsibilities:
  - Load environment variables and config (API key, timezone, log level)
  - Initialize data directories
  - Create SQLite database and run migrations
  - Initialize message and media stores
  - Create WhatsApp client and handle QR code authentication
  - Initialize webhook system and register primary webhook from env var
  - Create MCP server with all capabilities (tools, prompts, resources)
  - Setup HTTP server with health check and MCP endpoints
  - Handle graceful shutdown on interrupt signal

**MCP HTTP Endpoints:**
- Location: `main.go` HTTP handler setup
- Entry points:
  - `/health` - Health check endpoint (checks WhatsApp connection status)
  - `/mcp/{apiKey}` - MCP JSON-RPC endpoint (API key extracted from path)
  - `/api/webhooks` - Webhook CRUD operations (POST to create, GET to list)
  - `/api/webhooks/{webhookID}` - Individual webhook operations (GET, PUT, DELETE)

**Event Handler Entry Point:**
- Location: `whatsapp/handlers.go` eventHandler()
- Triggers: whatsmeow library event emission
- Responsibilities: Routes events (Message, HistorySync, Contact, PushName, GroupInfo) to appropriate handlers

**Migration CLI Tool:**
- Location: `cmd/migrate/main.go`
- Triggers: Manual invocation via `go run cmd/migrate/main.go`
- Responsibilities: Create, inspect status of, and apply database migrations

## Error Handling

**Strategy:** Layered error propagation with context-specific recovery

**Patterns:**
- Database errors wrapped with `fmt.Errorf()` for context preservation
- WhatsApp connection failures logged and trigger graceful degradation (health check fails)
- Webhook delivery failures queued for retry (not blocking message storage)
- MCP tool validation errors returned as error responses to client
- Malformed timestamps or invalid JIDs rejected at handler boundary with descriptive messages
- Media download failures logged and don't block message storage (media optional)

## Cross-Cutting Concerns

**Logging:** 
- Framework: Built-in Go log package for startup/shutdown, whatsmeow util/log for WhatsApp client
- Approach: Multi-output logging (stdout + file at `data/whatsapp.log`); configurable level (DEBUG, INFO, WARN, ERROR)
- Impl: `whatsapp.fileLogger` wraps whatsmeow logger to write to both stdout and file

**Validation:**
- Approach: Input validation at MCP handler boundary (parameter presence, format checking)
- Timestamp parsing: Flexible format support (ISO 8601 with timezone conversion)
- JID validation: Implicit (rely on WhatsApp client normalization)
- Pattern validation: Glob pattern detection via `strings.ContainsAny(query, "*?[")`

**Authentication:**
- WhatsApp: QR code scanning on first login (stored in whatsapp_auth.db by whatsmeow)
- MCP API: API key in URL path (`/mcp/{apiKey}`) validated on every request
- Webhook: API key required in Authorization header for webhook management endpoints

**Timezone Handling:**
- Loaded from TIMEZONE env var (default UTC)
- Applied to message timestamp formatting in all MCP responses
- Timestamp parsing respects configured timezone for ISO 8601 input

---

*Architecture analysis: 2026-04-21*
