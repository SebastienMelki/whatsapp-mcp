# Testing Patterns

**Analysis Date:** 2026-04-21

## Current Testing Status

**No automated tests detected.** This project contains no `*_test.go` files. Testing is currently manual and informal.

## Test Framework Setup

**Recommended Framework:**
- Go's standard `testing` package (built-in, no external dependency)
- Test files follow Go convention: `{filename}_test.go` in same package as source

**Standard Test Command:**
```bash
go test ./...              # Run all tests recursively
go test -v ./...           # Verbose output
go test -cover ./...       # With coverage reporting
go test -run TestName ./path # Run specific test
```

## Suggested Test File Organization

**Location:** Co-located with source files

**Naming Pattern:**
- `storage/messages.go` → `storage/messages_test.go`
- `webhook/webhook.go` → `webhook/webhook_test.go`
- `mcp/handlers.go` → `mcp/handlers_test.go`

**Directory Structure:**
```
storage/
├── messages.go
├── messages_test.go
├── db.go
├── db_test.go
├── chats.go
├── chats_test.go
└── ...

webhook/
├── webhook.go
├── webhook_test.go
├── delivery.go
├── delivery_test.go
└── ...
```

## Test Structure Pattern

**Standard Go Test Organization:**
```go
package storage

import (
	"testing"
	"database/sql"
)

// TestMessageStore_SaveMessage tests the SaveMessage method
func TestMessageStore_SaveMessage(t *testing.T) {
	// Setup
	db := setupTestDB(t)
	defer db.Close()
	store := NewMessageStore(db)
	
	msg := Message{
		ID:        "test-id",
		ChatJID:   "1234@s.whatsapp.net",
		SenderJID: "5678@s.whatsapp.net",
		Text:      "Hello, world!",
	}

	// Execute
	err := store.SaveMessage(msg)

	// Assert
	if err != nil {
		t.Fatalf("SaveMessage failed: %v", err)
	}

	// Verify by retrieving
	retrieved, err := store.GetMessageByID(msg.ID)
	if err != nil {
		t.Fatalf("GetMessageByID failed: %v", err)
	}
	if retrieved == nil {
		t.Fatal("Expected message, got nil")
	}
	if retrieved.Text != msg.Text {
		t.Errorf("Expected text %q, got %q", msg.Text, retrieved.Text)
	}
}

// TestMessageStore_SaveBulk tests bulk message insertion
func TestMessageStore_SaveBulk(t *testing.T) {
	// Setup
	db := setupTestDB(t)
	defer db.Close()
	store := NewMessageStore(db)

	messages := []Message{
		{ID: "msg1", ChatJID: "chat@s.whatsapp.net", Text: "First"},
		{ID: "msg2", ChatJID: "chat@s.whatsapp.net", Text: "Second"},
		{ID: "msg3", ChatJID: "chat@s.whatsapp.net", Text: "Third"},
	}

	// Execute
	err := store.SaveBulk(messages)
	if err != nil {
		t.Fatalf("SaveBulk failed: %v", err)
	}

	// Verify count
	retrieved, err := store.GetChatMessages("chat@s.whatsapp.net", 10, 0)
	if err != nil {
		t.Fatalf("GetChatMessages failed: %v", err)
	}
	if len(retrieved) != len(messages) {
		t.Errorf("Expected %d messages, got %d", len(messages), len(retrieved))
	}
}
```

## Database Test Fixtures

**Setup Pattern:**
```go
// setupTestDB creates an in-memory SQLite database for testing
func setupTestDB(t *testing.T) *sql.DB {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("Failed to create test database: %v", err)
	}

	// Run migrations to set up schema
	migrator := NewMigrator(db)
	if err := migrator.Migrate(); err != nil {
		t.Fatalf("Migration failed: %v", err)
	}

	return db
}

// setupTestMessages inserts standard test data
func setupTestMessages(t *testing.T, store *MessageStore, count int) []Message {
	messages := make([]Message, count)
	for i := 0; i < count; i++ {
		messages[i] = Message{
			ID:        fmt.Sprintf("msg-%d", i),
			ChatJID:   "test-chat@s.whatsapp.net",
			SenderJID: "test-sender@s.whatsapp.net",
			Text:      fmt.Sprintf("Test message %d", i),
			Timestamp: time.Now().Add(-time.Duration(count-i) * time.Minute),
		}
	}

	if err := store.SaveBulk(messages); err != nil {
		t.Fatalf("Failed to set up test data: %v", err)
	}

	return messages
}
```

## Mocking Strategy

**What to Mock:**
- External API calls: WhatsApp client methods during webhook testing
- HTTP clients: test delivery failures and retries without network calls
- Database: use in-memory SQLite for integration tests
- Logger: inject test logger to verify logging behavior

**What NOT to Mock:**
- Database queries: use actual SQLite in-memory database (fast and accurate)
- Business logic: test actual implementation
- Type conversions and helpers

**HTTP Mocking Pattern:**
```go
import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWebhookDelivery(t *testing.T) {
	// Create a test server that tracks requests
	var gotRequest *http.Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRequest = r
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	// Create webhook pointing to test server
	webhook := storage.WebhookRegistration{
		ID:  "test-webhook",
		URL: server.URL,
	}

	payload := WebhookPayload{
		ID:        "test-event-id",
		EventType: "message.received",
	}

	// Test delivery
	manager := NewWebhookManager(store, config, logger)
	err := manager.TestDelivery(webhook, payload)

	// Verify
	if err != nil {
		t.Fatalf("Delivery failed: %v", err)
	}
	if gotRequest == nil {
		t.Fatal("Expected HTTP request to be made")
	}
	if gotRequest.Header.Get("X-Webhook-ID") != webhook.ID {
		t.Errorf("Expected webhook ID header, got %s", gotRequest.Header.Get("X-Webhook-ID"))
	}
}
```

## Test Coverage Targets

**Current Coverage:** Not enforced (no coverage reporting configured)

**Recommended Minimum Coverage:**
- Core business logic (storage, webhook delivery): 80%+
- Handler functions (MCP tools): 70%+
- Helper utilities: 60%+
- Configuration loading: 50%+

**Not Critical to Cover:**
- Main entry point (initialization order)
- Third-party library wrappers (heavy reliance on external APIs)
- Error cases that are extremely difficult to trigger

## Test Types

**Unit Tests:**
- Scope: Individual functions and methods in isolation
- Example: `MessageStore.SaveMessage()`, `formatFileSize()`, `detectPatternType()`
- Approach: Mock external dependencies, test business logic paths

**Integration Tests:**
- Scope: Component interactions with real dependencies (especially database)
- Example: `MessageStore.SearchMessages()` with actual SQLite, webhook delivery with recorded attempts
- Approach: Set up test database, verify side effects

**Example of integration test:**
```go
func TestMessageStore_SearchMessages_Integration(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	store := NewMessageStore(db)

	// Set up test data
	messages := setupTestMessages(t, store, 10)

	// Search
	results, err := store.SearchMessages("Test", 5)
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}

	// Verify results match messages
	if len(results) != len(messages) {
		t.Errorf("Expected %d results, got %d", len(messages), len(results))
	}
}
```

**E2E Tests:**
- Status: Not currently implemented
- Would test: Full workflow from WhatsApp client through MCP handlers to webhook delivery
- Requires: WhatsApp account for testing (not practical for CI)

## Common Testing Patterns for This Codebase

**Error Path Testing:**
```go
func TestMessageStore_SaveMessage_InvalidData(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	store := NewMessageStore(db)

	// Test with invalid message (empty ID)
	msg := Message{
		ID:      "", // Invalid
		ChatJID: "chat@s.whatsapp.net",
		Text:    "Test",
	}

	err := store.SaveMessage(msg)
	if err == nil {
		t.Error("Expected error for empty message ID, got nil")
	}
}
```

**Timestamp Handling Testing:**
```go
func TestMCPServer_ParseTimestamp(t *testing.T) {
	tz, _ := time.LoadLocation("UTC")
	server := &MCPServer{timezone: tz}

	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{"ISO format with time", "2026-04-21T15:04:05", false},
		{"ISO format without time", "2026-04-21", false},
		{"Space separated datetime", "2026-04-21 15:04:05", false},
		{"Invalid format", "04/21/2026", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := server.parseTimestamp(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("parseTimestamp() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
```

**Context and Cancellation Testing:**
```go
func TestWebhookManager_Shutdown(t *testing.T) {
	store := setupTestWebhookStore(t)
	config := &Config{WorkerPoolSize: 2}
	logger := log.New(io.Discard, "", 0) // Discard logs

	manager := NewWebhookManager(store, config, logger)
	manager.Start()

	// Stop the manager
	manager.Stop()

	// Try to emit an event after shutdown
	// Should be handled gracefully (not panic)
	msg := storage.MessageWithNames{ID: "test"}
	err := manager.EmitMessageEvent(msg)

	// Verify graceful handling
	if err != nil && !strings.Contains(err.Error(), "context canceled") {
		t.Errorf("Unexpected error after shutdown: %v", err)
	}
}
```

## Best Practices for This Codebase

1. **Test Database Isolation:** Each test gets its own in-memory SQLite database via `setupTestDB()`
2. **Setup/Teardown:** Use `defer db.Close()` to ensure cleanup
3. **Test Data Builders:** Create helper functions like `setupTestMessages()` to reduce boilerplate
4. **Descriptive Test Names:** `TestMessageStore_SaveMessage_WithValidData` is better than `TestSave`
5. **Table-Driven Tests:** Use for multiple scenarios: timestamp parsing, pattern matching, config loading
6. **Assertion Clarity:** Use `t.Errorf()` for assertion failures with clear messages
7. **Focus on Behavior:** Test what the code does, not how it does it

## Running Tests

```bash
# Run all tests with output
go test -v ./...

# Run with coverage
go test -cover ./...

# Generate coverage report
go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out

# Run specific package tests
go test -v ./storage
go test -v ./webhook

# Run tests matching pattern
go test -run TestMessageStore ./storage

# Run with race detector (find concurrency issues)
go test -race ./...
```

---

*Testing analysis: 2026-04-21*
