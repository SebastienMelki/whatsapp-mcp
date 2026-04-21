# Codebase Structure

**Analysis Date:** 2026-04-21

## Directory Layout

```
whatsapp-mcp/
├── main.go                    # Application entry point (bootstraps server)
├── go.mod                     # Go module dependencies
├── go.sum                     # Go module checksums
├── Dockerfile                 # Container image definition
├── docker-compose.yml         # Docker Compose configuration
├── .env.example               # Example environment variables
├── README.md                  # Project documentation
├── CONTRIBUTING.md            # Contribution guidelines
├── LICENSE                    # Project license
├── .github/                   # GitHub configuration (workflows, CI)
├── .planning/                 # GSD planning documents
│   └── codebase/              # Codebase analysis documents
├── cmd/                       # Command-line tools
│   └── migrate/               # Database migration CLI tool
│       └── main.go            # Migration command implementation
├── config/                    # Configuration utilities
│   └── env.go                 # Environment variable loading helpers
├── paths/                     # Path and directory management
│   └── paths.go               # Data directory paths and initialization
├── mcp/                       # MCP (Model Context Protocol) server
│   ├── server.go              # MCP server initialization and setup
│   ├── tools.go               # Tool definitions and registration
│   ├── handlers.go            # Tool request handlers (business logic)
│   ├── prompts.go             # Prompt definitions for workflows
│   └── resources.go           # Resource definitions (guides and media)
├── whatsapp/                  # WhatsApp client integration
│   ├── client.go              # WhatsApp client wrapper and initialization
│   ├── handlers.go            # Event handlers (message, contact, history)
│   ├── config.go              # Media configuration loading
│   └── media.go               # Media download and management
├── storage/                   # Data persistence layer
│   ├── db.go                  # Database initialization and connection
│   ├── messages.go            # Message store (save, query, search)
│   ├── chats.go               # Chat store (listing, searching)
│   ├── media.go               # Media metadata store
│   ├── push_names.go          # Push name store (WhatsApp display names)
│   ├── webhooks.go            # Webhook registration store
│   ├── migrator.go            # Migration execution engine
│   └── migrations/            # SQL migration files (versioned)
│       ├── 001_initial_schema.sql
│       ├── 002_add_webhooks.sql
│       └── ...
└── webhook/                   # Webhook delivery system
    ├── webhook.go             # Webhook manager (async delivery)
    ├── delivery.go            # HTTP delivery with retry logic
    ├── handler.go             # REST API handlers (register/list/delete)
    └── config.go              # Webhook system configuration

```

## Directory Purposes

**Root:**
- Purpose: Application entry point and configuration
- Contains: Go module files, Docker config, documentation, environment examples
- Key files: `main.go`, `.env.example`, `go.mod`

**cmd/migrate/**
- Purpose: Database schema migration management CLI
- Contains: Migration creation, status inspection, and upgrade tools
- Key files: `cmd/migrate/main.go`

**config/**
- Purpose: Environment variable loading and parsing utilities
- Contains: Helper functions with defaults for string, bool, int, int64 types
- Key files: `config/env.go`

**paths/**
- Purpose: Centralized data directory management and path constants
- Contains: Data directory initialization, path definitions for databases and logs
- Key files: `paths/paths.go`

**mcp/**
- Purpose: Model Context Protocol server exposing WhatsApp operations to AI assistants
- Contains: 
  - Server bootstrap (MCPServer struct, GetServer method)
  - Tool definitions (7 tools: list_chats, get_chat_messages, search_messages, find_chat, send_message, load_more_messages, get_my_info)
  - Prompt definitions (4 prompts: search_person_messages, get_context_about_person, analyze_conversation, search_keyword)
  - Resource guides (JID format, search patterns, workflows, cross-chat search)
  - Dynamic media resource template for fetching media by message ID
- Key files: `mcp/server.go`, `mcp/tools.go`, `mcp/handlers.go`, `mcp/prompts.go`, `mcp/resources.go`

**whatsapp/**
- Purpose: WhatsApp Web integration via whatsmeow library
- Contains:
  - Client wrapper with event handling, logging, media management
  - Event handlers for message reception, history sync, contacts, push names, group info
  - JID normalization (converts LID to phone number format)
  - Media auto-download configuration
  - File-based logging alongside stdout
- Key files: `whatsapp/client.go`, `whatsapp/handlers.go`

**storage/**
- Purpose: SQLite persistence for messages, chats, media metadata, push names, webhooks
- Contains:
  - Database connection setup with pragmas (foreign keys, WAL mode, busy timeout)
  - Migration system with version tracking and checksums
  - Four store types: MessageStore, ChatStore, MediaStore, WebhookStore
  - Message querying with pattern matching (glob wildcards: *, ?, [])
  - Bulk operations for efficient history syncing
- Key files: 
  - `storage/db.go` - Database initialization
  - `storage/messages.go` - Message persistence and queries
  - `storage/chats.go` - Chat listing and lookup
  - `storage/media.go` - Media metadata tracking
  - `storage/webhooks.go` - Webhook registration CRUD
  - `storage/migrator.go` - Migration execution with version tracking
  - `storage/migrations/` - SQL migration files

**webhook/**
- Purpose: Async webhook delivery for external integrations (e.g., automation platforms)
- Contains:
  - Webhook manager with concurrent worker pool (configurable workers)
  - HTTP delivery with exponential backoff retry (0s, 5s, 15s)
  - Event filtering by type (currently supports "message" events)
  - REST API handlers for webhook registration/management
  - Webhook payload structure (ID, event_type, timestamp, data with message details)
- Key files: `webhook/webhook.go`, `webhook/delivery.go`, `webhook/handler.go`, `webhook/config.go`

## Key File Locations

**Entry Points:**
- `main.go`: Primary application entry point
- `mcp/server.go`: MCP server initialization (NewMCPServer constructor)
- `whatsapp/client.go`: WhatsApp client initialization (NewClient constructor)
- `cmd/migrate/main.go`: Database migration CLI

**Configuration:**
- `.env.example`: Required and optional environment variables
- `config/env.go`: Environment variable loading helpers
- `webhook/config.go`: Webhook system configuration (retries, timeouts, worker pool)
- `whatsapp/config.go`: Media auto-download configuration

**Core Logic:**
- `mcp/tools.go`: Tool definitions (7 exported operations)
- `mcp/handlers.go`: Handler implementations with business logic
- `whatsapp/handlers.go`: Event processing and normalization
- `storage/messages.go`: Message querying with pattern matching
- `webhook/delivery.go`: Retry logic and HTTP delivery

**Testing:**
- No dedicated test directory; follow Go convention of `*_test.go` files alongside implementation

**Data Directories (Runtime):**
- `data/db/messages.db` - Messages and chats SQLite database
- `data/db/whatsapp_auth.db` - WhatsApp authentication state (whatsmeow managed)
- `data/media/` - Downloaded media files organized by type/date
- `data/whatsapp.log` - Application logs

## Naming Conventions

**Files:**
- `.go` files use lowercase with underscores: `client.go`, `handlers.go`, `push_names.go`
- Package names are lowercase: `mcp`, `whatsapp`, `storage`, `webhook`, `config`, `paths`
- Migration files: `NNN_description.sql` (3-digit version + snake_case description)

**Directories:**
- All lowercase, no hyphens except project root
- Semantic naming: `mcp` (feature), `storage` (layer), `webhook` (feature), `config` (utilities)

**Functions/Types:**
- Public (exported): PascalCase (e.g., `NewMCPServer`, `SaveMessage`, `MessageStore`)
- Private: camelCase (e.g., `eventHandler`, `normalizeJID`, `formatDateTime`)
- Interface names end with "er": `WebhookManager`, `MessageStore`, `Logger`

**Constants:**
- UPPERCASE with underscores: `DataDir`, `MessagesDBPath`, `WhatsAppAuthDBPath`
- Grouped semantically: database paths, directory paths, file paths

## Where to Add New Code

**New MCP Tool:**
1. Add tool definition in `mcp/tools.go` using `m.server.AddTool()` pattern
2. Implement handler in `mcp/handlers.go` (naming: `handleToolName`)
3. Handler should validate parameters, query storage, and return mcp.Result
4. Add documentation and examples to `mcp/resources.go` if user-facing

**New MCP Prompt:**
1. Add prompt definition in `mcp/prompts.go` using `m.server.AddPrompt()` pattern
2. Implement handler in `mcp/prompts.go` (naming: `handlePromptNamePrompt`)
3. Handler should return mcp.GetPromptResult with formatted text guidance

**New MCP Resource:**
1. Add resource or resource template in `mcp/resources.go` using `m.server.AddResource()` or `m.server.AddResourceTemplate()`
2. Implement handler in `mcp/resources.go` (naming: `handleResourceName`)
3. Return mcp.ResourceContents with markdown or binary content

**New Storage Feature:**
1. Create new file in `storage/` (e.g., `users.go`) with Store type and methods
2. Add store constructor in same file (naming: `NewUserStore`)
3. Add database initialization/schema in `storage/db.go` or migration
4. Query builders follow pattern: `func (s *Store) MethodName(ctx, params) (result, error)`

**New WhatsApp Event Handler:**
1. Add handler method in `whatsapp/handlers.go` (naming: `handle*Event`)
2. Register in `eventHandler()` switch statement
3. Normalize JIDs using `c.normalizeJID()`
4. Persist data via appropriate store and emit webhooks

**New Webhook Event Type:**
1. Add event type constant in `webhook/webhook.go`
2. Create payload structure extending `WebhookPayload` or `MessageEventData`
3. Emit event via `webhookManager.EmitEvent()` in relevant handler
4. Update webhook filter logic in `delivery.go` if selective delivery needed

**Database Migrations:**
1. Run: `go run cmd/migrate/main.go create description_here`
2. Edit generated `storage/migrations/NNN_description.sql` file
3. Add SQL statements with clear comments
4. Migrations auto-run on application startup via `migrator.Migrate()`

**Environment Configuration:**
1. Add constant to `.env.example` with documentation comment
2. Load in relevant package's config function using `config.GetEnv()` helpers
3. Provide sensible defaults (see webhook/config.go for pattern)
4. Document in README.md and CONTRIBUTING.md

## Special Directories

**storage/migrations/:**
- Purpose: Version-controlled SQL schema changes
- Generated: Manually via migration CLI tool
- Committed: Yes, always committed to version control
- Schema: 3-digit version prefix followed by description (e.g., `001_initial_schema.sql`)
- Content: SQL DDL/DML statements with metadata comments
- Execution: Automatic on startup; tracked in `migrations_applied` table

**data/:**
- Purpose: Runtime data storage (databases, logs, media)
- Generated: Automatically on first run
- Committed: No, in .gitignore
- Contents:
  - `db/messages.db` - Main SQLite database with messages, chats, webhooks
  - `db/whatsapp_auth.db` - WhatsApp authentication state
  - `media/` - Downloaded media files
  - `whatsapp.log` - Application logs

**.github/:**
- Purpose: GitHub-specific configuration
- Contents: CI/CD workflows, issue templates (if present)
- Committed: Yes

**.planning/:**
- Purpose: GSD (Generate → Structure → Design) planning and analysis
- Generated: By automated codebase analysis tools
- Contents: Architecture.md, Structure.md, Conventions.md, Testing.md, Stack.md, Integrations.md, Concerns.md
- Committed: Yes

---

*Structure analysis: 2026-04-21*
