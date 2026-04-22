package webhook

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"whatsapp-mcp/storage"
	"whatsapp-mcp/storage/messaging"
	"whatsapp-mcp/storage/webhooks"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestContains exercises the unexported contains() helper using the
// repo's canonical table-driven + plain-TestXxx style. See docs/testing.md
// for the Phase 1 testing conventions this file establishes.
func TestContains(t *testing.T) {
	tests := []struct {
		name  string
		slice []string
		item  string
		want  bool
	}{
		{"empty slice", []string{}, "a", false},
		{"nil slice", nil, "a", false},
		{"found first", []string{"a", "b", "c"}, "a", true},
		{"found middle", []string{"a", "b", "c"}, "b", true},
		{"found last", []string{"a", "b", "c"}, "c", true},
		{"not found", []string{"a", "b", "c"}, "z", false},
		{"single element match", []string{"msg"}, "msg", true},
		{"single element mismatch", []string{"msg"}, "other", false},
		{"duplicate items", []string{"a", "a", "b"}, "a", true},
		{"empty string match", []string{"", "b"}, "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := contains(tc.slice, tc.item)
			assert.Equal(t, tc.want, got)
		})
	}
}

// stubLogger is the repo's canonical handwritten stub for webhook.Logger.
// It records every call for later assertion. Per TEST-02, Phase 1 has no
// mock framework — every stub is handwritten in the file that needs it.
// See docs/testing.md §Mock Strategy.
//
// mu protects lines against concurrent access — the WebhookManager calls
// logger methods from worker goroutines concurrently with the test goroutine
// reading log.lines after Stop() returns.
type stubLogger struct {
	mu    sync.Mutex
	lines []string
}

// Printf records the formatted message.
func (s *stubLogger) Printf(format string, v ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lines = append(s.lines, fmt.Sprintf(format, v...))
}

// Println records the concatenated message.
func (s *stubLogger) Println(v ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lines = append(s.lines, fmt.Sprint(v...))
}

// TestStubLogger_RecordsCalls verifies the handwritten stub itself —
// this is the testing-the-test idiom that confirms the stub's assertions
// will fire correctly when used in subsequent tests (e.g. Plan 05's
// race-fix regression test).
func TestStubLogger_RecordsCalls(t *testing.T) {
	var log Logger = &stubLogger{}
	log.Printf("hello %s", "world")
	log.Println("goodbye")

	s := log.(*stubLogger)
	assert.Equal(t, []string{"hello world", "goodbye"}, s.lines)
}

// TestWebhookManager_Stop_DoesNotPanicOnInFlightRetry exercises the D-16
// regression: before the fix, Stop() closes m.deliveryChan before wg.Wait(),
// so a retry goroutine still in time.After(backoff) panics with "send on
// closed channel" when its select's `m.deliveryChan <- t` case fires.
//
// The fix extends the existing m.wg contract to retry goroutines and
// reorders Stop() to drain before closing.
func TestWebhookManager_Stop_DoesNotPanicOnInFlightRetry(t *testing.T) {
	// Dead HTTP endpoint — connection refused causes deliverWebhook to return
	// an error, triggering the retry scheduler at webhook.go:220.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.Close() // Close before any request so every POST fails immediately.

	cfg := &Config{
		WorkerPoolSize:    1,
		ChannelBufferSize: 10,
		MaxRetries:        2,
		// Long backoff — ensures the retry goroutine is still parked in
		// time.After when Stop() fires. If this completes before Stop(), the
		// race isn't exercised.
		RetryBackoff:    []time.Duration{10 * time.Second},
		DeliveryTimeout: 1 * time.Second,
	}

	ctx := context.Background()
	repo := newInMemoryWebhookStore(t)
	err := repo.CreateWebhook(ctx, webhooks.Registration{
		ID:         "test-webhook-1",
		URL:        srv.URL,
		EventTypes: []string{"message"},
		Active:     true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	})
	require.NoError(t, err)

	mgr := NewWebhookManager(repo, cfg, &stubLogger{})
	mgr.Start()

	// Trigger a failing delivery.
	err = mgr.EmitMessageEvent(messaging.MessageWithNames{
		Message: messaging.Message{
			ID:        "msg-1",
			ChatJID:   "1234@s.whatsapp.net",
			SenderJID: "1234@s.whatsapp.net",
			Text:      "race trigger",
			Timestamp: time.Now(),
		},
	})
	require.NoError(t, err)

	// Give the worker a moment to dequeue + fail + schedule the retry goroutine.
	time.Sleep(200 * time.Millisecond)

	// Stop while the retry goroutine is still in time.After(10s).
	// BEFORE FIX: panics with "send on closed channel".
	// AFTER FIX: cancel() → wg.Wait (retry goroutine hits ctx.Done, exits) → close(chan).
	require.NotPanics(t, func() {
		mgr.Stop()
	})
}

// TestWebhookManager_Stop_DrainsInflightRetries confirms wg.Wait observed
// the retry goroutine's Done (rather than hitting the 30s timeout).
func TestWebhookManager_Stop_DrainsInflightRetries(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.Close()

	cfg := &Config{
		WorkerPoolSize:    1,
		ChannelBufferSize: 10,
		MaxRetries:        2,
		RetryBackoff:      []time.Duration{10 * time.Second},
		DeliveryTimeout:   1 * time.Second,
	}

	ctx := context.Background()
	repo := newInMemoryWebhookStore(t)
	err := repo.CreateWebhook(ctx, webhooks.Registration{
		ID:         "test-webhook-2",
		URL:        srv.URL,
		EventTypes: []string{"message"},
		Active:     true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	})
	require.NoError(t, err)

	log := &stubLogger{}
	mgr := NewWebhookManager(repo, cfg, log)
	mgr.Start()

	err = mgr.EmitMessageEvent(messaging.MessageWithNames{
		Message: messaging.Message{
			ID:        "msg-2",
			ChatJID:   "1234@s.whatsapp.net",
			SenderJID: "1234@s.whatsapp.net",
			Text:      "drain trigger",
			Timestamp: time.Now(),
		},
	})
	require.NoError(t, err)

	time.Sleep(200 * time.Millisecond)

	stopStart := time.Now()
	mgr.Stop()
	stopDuration := time.Since(stopStart)

	// With the fix: ctx.Done unblocks the retry goroutine immediately; wg.Wait
	// returns almost instantly; Stop() finishes well under the 30s timeout.
	require.Less(t, stopDuration, 5*time.Second, "Stop() should drain via ctx.Done, not hit 30s timeout")

	// At least one "stopped gracefully" log line should be present; the
	// "did not stop within timeout" warning should NOT appear.
	gracefulSeen := false
	timeoutSeen := false
	for _, line := range log.lines {
		if line == "All webhook workers stopped gracefully" {
			gracefulSeen = true
		}
		if line == "Warning: Webhook workers did not stop within timeout" {
			timeoutSeen = true
		}
	}
	require.True(t, gracefulSeen, "expected graceful-shutdown log line")
	require.False(t, timeoutSeen, "Stop() must not hit the 30s timeout")
}

// newInMemoryWebhookStore returns a webhooks.Repository backed by an
// in-memory SQLite instance with migrations applied. Kept private to the
// test file because Phase 1 has no shared test-helper package yet
// (Phase 2 introduces a canonical test-factory).
//
// Verified 2026-04-22 against storage/ signatures:
//
//	storage/db.go:18         sql.Open("sqlite", GetConnectionString())
//	storage/webhooks.go:49   func NewWebhookStore(db *sql.DB) *WebhookStore
//	storage/migrator.go:35   func NewMigrator(db *sql.DB) *Migrator
//	storage/migrator.go:40   func (m *Migrator) Migrate() error
//
// Per CLAUDE.md §Testing: real in-memory SQLite — never mocked.
func newInMemoryWebhookStore(t *testing.T) webhooks.Repository {
	t.Helper()

	// modernc.org/sqlite accepts `:memory:` directly; the import side-effect
	// `_ "modernc.org/sqlite"` is already pulled in transitively via storage/db.go,
	// so the driver is registered by the time the test binary links.
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err, "open in-memory sqlite")
	t.Cleanup(func() { _ = db.Close() })

	require.NoError(t, db.Ping(), "ping in-memory sqlite")

	// Apply schema via the production migrator — mirrors storage.InitDB()
	// without touching the on-disk DB path.
	migrator := storage.NewMigrator(db)
	require.NoError(t, migrator.Migrate(), "run migrations on in-memory sqlite")

	return webhooks.NewRepository(db)
}
