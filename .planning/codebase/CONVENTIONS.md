# Coding Conventions

**Analysis Date:** 2026-04-21

## Naming Patterns

**Files:**
- Package files use lowercase with underscores for clarity: `messages.go`, `delivery.go`, `handlers.go`
- Each package has clear purpose with descriptive names: `storage/`, `webhook/`, `mcp/`, `whatsapp/`
- Migration files use numbered prefixes: `001_initial_schema.sql`, `002_add_feature.sql`
- Command/tool files in `cmd/` subdirectories: `cmd/migrate/main.go`

**Functions:**
- Exported functions use PascalCase: `NewMessageStore()`, `SaveMessage()`, `GetChatMessages()`
- Unexported helper functions use camelCase: `scanMessages()`, `getDisplayName()`, `formatFileSize()`
- Handler functions use verb-noun pattern: `handleListChats()`, `handleGetChatMessages()`, `handleSendMessage()`
- Configuration loaders use `Load` prefix: `LoadConfig()`, `LoadMediaConfig()`

**Variables:**
- Local variables use camelCase: `msgStore`, `waClient`, `webhookManager`, `deliveryAttempt`
- Constants use camelCase for unexported: `const KB = 1024`, `const MB = KB * 1024`
- Interface variables prefer descriptive names: `webhookManager` rather than `wm`, `mediaStore` rather than `ms`

**Types:**
- Structs use PascalCase: `Message`, `MessageStore`, `WebhookPayload`, `MessageEventData`
- Struct fields use PascalCase: `ID`, `ChatJID`, `SenderJID`, `MessageType`
- Interface types use PascalCase with `er` or descriptive suffix: `Logger`, `WebhookManager`
- Nullable database fields use `sql.Null*` types: `sql.NullString`, `sql.NullInt64`

## Code Style

**Formatting:**
- All code follows `gofmt` standard (Go's built-in formatter)
- Tab indentation (Go standard)
- Max line length follows Go conventions (typically 80-100 chars but Go doesn't enforce)
- No explicit linting tool detected; relies on Go conventions

**Comments:**
- Exported functions have doc comments: `// NewMessageStore creates a new message store instance.`
- Unexported functions may have comments for clarity: `// scanMessages converts SQL rows into Message objects.`
- Inline comments explain non-obvious logic: `// Enqueue delivery task (non-blocking)`, `// Channel full - log warning but don't block message processing`

**Error Handling:**
- Errors are wrapped with context using `fmt.Errorf`: `fmt.Errorf("failed to save message: %w", err)`
- Early return pattern for error checks: check immediately, return error at start of function
- Error logging includes context: webhook delivery logs include webhook ID, payload ID, attempt number
- Custom errors record additional metadata: `DeliveryAttempt` struct captures status codes, attempt numbers, error messages

## Import Organization

**Order:**
1. Standard library imports: `context`, `fmt`, `log`, `os`, `sync`, `time`, `database/sql`, etc.
2. External third-party imports: `github.com/google/uuid`, `github.com/mark3labs/mcp-go`, `go.mau.fi/whatsmeow`, etc.
3. Internal/local module imports: `whatsapp-mcp/paths`, `whatsapp-mcp/storage`, `whatsapp-mcp/webhook`, etc.

Example from `webhook/webhook.go`:
```go
import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"whatsapp-mcp/storage"

	"github.com/google/uuid"
)
```

**Path Aliases:**
- No aliases used; imports use full module paths
- Module root is `whatsapp-mcp` as declared in `go.mod`

## Error Handling

**Patterns:**
- Immediate error checks: returned errors are checked right after operations
- Error wrapping preserves context: `fmt.Errorf("failed to marshal payload: %w", err)` preserves original error
- Nil checks for optional results: `if msg == nil { return nil }` for database queries that may return no rows
- Timeout and context cancellation handling: webhook manager uses context.Done() to handle graceful shutdown
- Logging of unexpected errors: warnings logged when operations fail but shouldn't block processing

**Example from `webhook/delivery.go`:**
```go
if err != nil {
	return m.recordFailure(webhook, payload, attempt, 0, fmt.Errorf("failed to marshal payload: %w", err))
}
```

**Example from `storage/messages.go`:**
```go
if err == sql.ErrNoRows {
	return nil, nil
}
if err != nil {
	return nil, err
}
```

## Logging

**Framework:** Standard Go `log` package and custom logger interfaces

**Patterns:**
- Logging is initialized per-component: `webhookLogger := log.New(os.Stdout, "[WEBHOOK] ", log.LstdFlags)`
- Logger interfaces are defined locally: `type Logger interface { Printf(format string, v ...any); Println(v ...any) }`
- Structured logging for context: log messages include IDs and state: `m.log.Printf("Worker %d processing webhook %s", id, task.webhook.ID)`
- Warning vs error distinction: `log.Printf("Warning: ...")` for non-critical issues vs fatal errors
- Debug logging controlled by log level: `logger.Infof()`, `logger.Debugf()`, `logger.Warnf()`, `logger.Errorf()`

**Example from `main.go`:**
```go
webhookLogger := log.New(os.Stdout, "[WEBHOOK] ", log.LstdFlags)
webhookManager := webhook.NewWebhookManager(webhookStore, webhookConfig, webhookLogger)
```

**Example from `webhook/webhook.go`:**
```go
m.log.Printf("Delivering webhook: webhook_id=%s payload_id=%s attempt=%d url=%s",
	webhook.ID, payload.ID, attempt, webhook.URL)
```

## Function Design

**Size:** Functions are kept reasonably small and focused. Typical patterns:
- Data retrieval methods: 10-30 lines (queries + scanning)
- Handler methods: 20-50 lines (parsing, business logic, formatting)
- Worker loops: 15-30 lines (task processing, retry logic)
- Helpers: 5-15 lines (formatting, conversions)

**Parameters:**
- Use concrete types, not interfaces (except for explicit abstraction like `Logger`)
- Accept minimal parameters; use receiver for stateful operations
- Variadic args rare; prefer slices: `[]any` for database arguments
- Optional parameters use nil/default values or separate methods

**Return Values:**
- Single-return pattern for simple operations: `func (s *MessageStore) SaveMessage(msg Message) error`
- Tuple returns for query operations: `([]Message, error)` or `(*Message, error)`
- Pointer returns for optional values: `*Message` returns `nil` if not found
- Error always last in return tuple

**Example from `storage/messages.go`:**
```go
func (s *MessageStore) GetChatMessagesWithNamesFiltered(
	chatJID string,
	limit int,
	beforeTimestamp *time.Time,
	afterTimestamp *time.Time,
	senderJID string,
) ([]MessageWithNames, error) {
	// Implementation
}
```

## Module Design

**Exports:**
- Each package exports main types and constructors: `NewMessageStore`, `NewWebhookManager`, `NewClient`
- Unexported helper types remain private: `deliveryTask`, `fileLogger`
- Public structs have all exported fields: `Message`, `Chat`, `WebhookPayload`
- Configuration loading is exported: `LoadConfig()` in each package

**Struct Organization:**
- Related fields grouped together in structs
- Private fields for implementation details: `db *sql.DB` in `MessageStore`
- Public fields for value objects: `Message`, `Chat`

**Example from `webhook/webhook.go`:**
```go
// Public configuration struct
type Config struct {
	PrimaryURL        string          // From WEBHOOK_URL env var
	MaxRetries        int             // Maximum delivery retry attempts
	RetryBackoff      []time.Duration // Backoff duration between retries
	DeliveryTimeout   time.Duration   // HTTP request timeout
	WorkerPoolSize    int             // Number of concurrent delivery workers
	ChannelBufferSize int             // Size of delivery queue buffer
}

// Unexported implementation detail
type deliveryTask struct {
	webhook storage.WebhookRegistration
	payload WebhookPayload
	attempt int
}
```

## Concurrency Patterns

**Goroutines:**
- Worker pool pattern for concurrent operations: webhook manager uses configurable worker pool
- Context-based lifecycle management: context.WithCancel for graceful shutdown
- Sync.WaitGroup for coordinating goroutine completion
- Non-blocking channel sends with fallback: attempts to send with select/default

**Example from `webhook/webhook.go`:**
```go
select {
case m.deliveryChan <- task:
	// Enqueued successfully
default:
	// Channel full - log warning but don't block message processing
	m.log.Printf("Warning: Webhook delivery queue full, dropping event for webhook %s", webhook.ID)
}
```

## Database Patterns

**Transactions:**
- Bulk operations wrapped in transactions: `SaveBulk()` uses `Begin()` and `Commit()`
- Deferred rollback for safety: `defer tx.Rollback()`
- Prepared statements for repeated operations: `tx.Prepare()` in bulk operations

**Null Handling:**
- SQL null types for optional columns: `sql.NullString`, `sql.NullInt64`
- Conditional population of optional fields based on `.Valid` check
- Pointer types for optional values: `*MediaMetadata`, `*int`, `*time.Time`

**Example from `storage/messages.go`:**
```go
var mediaFilePath, mediaFileName, mediaMimeType sql.NullString
var mediaFileSize sql.NullInt64

// ...scanning...

if mediaFileName.Valid && mediaMimeType.Valid {
	meta := &MediaMetadata{
		MessageID:      msg.ID,
		FileName:       mediaFileName.String,
		FileSize:       mediaFileSize.Int64,
		MimeType:       mediaMimeType.String,
		DownloadStatus: "pending",
	}
	msg.MediaMetadata = meta
}
```

## Testing & Documentation

**Comments for Exported Types:**
- All exported functions and types have doc comments
- Comments explain the "why" and intended use: `// SaveBulk saves multiple messages in a single transaction. This is optimized for history sync operations.`

**Configuration Comments:**
- Struct fields have comments explaining their purpose
- Environment variable sources are documented: `// From WEBHOOK_URL env var`

---

*Convention analysis: 2026-04-21*
