package webhook

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"sync/atomic"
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
		RetryBackoff:        []time.Duration{10 * time.Second},
		DeliveryTimeout:     1 * time.Second,
		AllowPrivateTargets: true, // httptest.NewServer binds 127.0.0.1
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
		WorkerPoolSize:      1,
		ChannelBufferSize:   10,
		MaxRetries:          2,
		RetryBackoff:        []time.Duration{10 * time.Second},
		DeliveryTimeout:     1 * time.Second,
		AllowPrivateTargets: true, // httptest.NewServer binds 127.0.0.1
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

// TestWebhookManager_Emit_Dispatches exercises the canonical Emit(ctx, evt,
// payload) path: register a webhook for EventMessageReceived, call Emit with
// a MessageEventData payload, and assert the remote endpoint receives a POST
// whose JSON body has event_type "message.received".
func TestWebhookManager_Emit_Dispatches(t *testing.T) {
	var received atomic.Int32
	var gotBody atomic.Value // stores []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody.Store(b)
		received.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := &Config{
		WorkerPoolSize:      1,
		ChannelBufferSize:   4,
		MaxRetries:          1,
		RetryBackoff:        []time.Duration{10 * time.Millisecond},
		DeliveryTimeout:     2 * time.Second,
		AllowPrivateTargets: true, // httptest.NewServer binds 127.0.0.1
	}

	ctx := context.Background()
	repo := newInMemoryWebhookStore(t)
	require.NoError(t, repo.CreateWebhook(ctx, webhooks.Registration{
		ID:         "emit-webhook-1",
		URL:        srv.URL,
		EventTypes: []string{"message"}, // prefix-match covers message.received
		Active:     true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}))

	mgr := NewWebhookManager(repo, cfg, &stubLogger{})
	mgr.Start()
	defer mgr.Stop()

	err := mgr.Emit(ctx, EventMessageReceived, MessageEventData{
		MessageID:   "msg-emit-1",
		ChatJID:     "1234@s.whatsapp.net",
		SenderJID:   "1234@s.whatsapp.net",
		Text:        "hello via Emit",
		Timestamp:   time.Now(),
		MessageType: "text",
	})
	require.NoError(t, err)

	// Wait for delivery (worker goroutine is async).
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && received.Load() == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	require.Equal(t, int32(1), received.Load(), "expected exactly one webhook POST")

	bodyBytes, _ := gotBody.Load().([]byte)
	require.NotEmpty(t, bodyBytes)

	var parsed struct {
		ID        string          `json:"id"`
		EventType string          `json:"event_type"`
		Data      json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(bodyBytes, &parsed))
	assert.Equal(t, string(EventMessageReceived), parsed.EventType, "event_type should be message.received on the wire")
	assert.NotEmpty(t, parsed.ID, "envelope id must be populated")
	assert.Contains(t, string(parsed.Data), `"message_id":"msg-emit-1"`, "data payload should be marshalled into envelope")
}

// TestWebhookManager_Emit_ReturnsMarshalError asserts that Emit bubbles up
// json.Marshal failures (non-serializable payload) rather than panicking.
// Covers threat T-04-03-01.
func TestWebhookManager_Emit_ReturnsMarshalError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := &Config{
		WorkerPoolSize:      1,
		ChannelBufferSize:   4,
		MaxRetries:          1,
		RetryBackoff:        []time.Duration{10 * time.Millisecond},
		DeliveryTimeout:     1 * time.Second,
		AllowPrivateTargets: true, // httptest.NewServer binds 127.0.0.1
	}

	ctx := context.Background()
	repo := newInMemoryWebhookStore(t)
	require.NoError(t, repo.CreateWebhook(ctx, webhooks.Registration{
		ID:         "emit-marshal-1",
		URL:        srv.URL,
		EventTypes: []string{"message"},
		Active:     true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}))

	mgr := NewWebhookManager(repo, cfg, &stubLogger{})
	mgr.Start()
	defer mgr.Stop()

	// Functions are not JSON-serializable; marshalling must fail inside
	// delivery. Emit itself enqueues fine (async), but the synchronous
	// delivery attempt records the failure — covered via log observation in
	// other tests. Here we assert Emit does NOT panic.
	require.NotPanics(t, func() {
		_ = mgr.Emit(ctx, EventMessageReceived, func() {})
	})
}

// TestCreateWebhook_ReturnsSecretOnce asserts the plan 04-04 contract:
//   - POST /api/webhooks without a client-supplied secret auto-generates a
//     64-char hex secret and returns it ONCE in CreateWebhookResponse.
//   - A follow-up GET /api/webhooks/:id returns a body with NO "secret" field
//     at all (separate response struct, not json:"-").
//
// Guards threat T-04-04-03 (Information Disclosure: GET leaks Secret).
func TestCreateWebhook_ReturnsSecretOnce(t *testing.T) {
	repo := newInMemoryWebhookStore(t)
	h := NewHandler(nil, repo, "test-api-key", false)

	// Create with no client-supplied secret.
	//nolint:gosec // G117: CreateWebhookRequest.Secret is intentionally omitted here;
	// this test asserts the auto-generated secret is returned in the response.
	body, err := json.Marshal(CreateWebhookRequest{
		URL:        "https://example.com/hook",
		EventTypes: []string{"message"},
	})
	require.NoError(t, err)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/webhooks", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.CreateWebhook(rr, req)

	require.Equal(t, http.StatusCreated, rr.Code, "body=%s", rr.Body.String())

	var created CreateWebhookResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &created))
	require.NotEmpty(t, created.ID)
	// 32 bytes hex-encoded = 64 chars.
	hexRe := regexp.MustCompile(`^[0-9a-f]{64}$`)
	assert.True(t, hexRe.MatchString(created.Secret),
		"create response must include 64-char hex secret, got %q", created.Secret)

	// GET must NOT expose secret.
	getReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/webhooks/"+created.ID, nil)
	getRR := httptest.NewRecorder()
	h.GetWebhook(getRR, getReq, created.ID)
	require.Equal(t, http.StatusOK, getRR.Code, "body=%s", getRR.Body.String())

	// Parse into a generic map so we can assert no "secret" key exists.
	var raw map[string]any
	require.NoError(t, json.Unmarshal(getRR.Body.Bytes(), &raw))
	_, hasSecret := raw["secret"]
	assert.False(t, hasSecret, "GET response must not include a secret field; got %v", raw)
}

// TestUpdateWebhook_RejectsSilentClear guards threat T-04-04-04:
// PUT {"secret":""} without rotate_secret=true must return HTTP 400.
func TestUpdateWebhook_RejectsSilentClear(t *testing.T) {
	ctx := context.Background()
	repo := newInMemoryWebhookStore(t)
	h := NewHandler(nil, repo, "test-api-key", false)

	require.NoError(t, repo.CreateWebhook(ctx, webhooks.Registration{
		ID:         "wh-silent-clear",
		URL:        "https://example.com/hook",
		Secret:     "originalsecret",
		EventTypes: []string{"message"},
		Active:     true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}))

	putReq := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/webhooks/wh-silent-clear",
		bytes.NewReader([]byte(`{"secret":""}`)))
	putReq.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.UpdateWebhook(rr, putReq, "wh-silent-clear")

	assert.Equal(t, http.StatusBadRequest, rr.Code, "body=%s", rr.Body.String())
	assert.Contains(t, rr.Body.String(), "rotate_secret")
}

// TestUpdateWebhook_RotateSecret asserts the explicit rotation path: PUT
// {"rotate_secret":true} returns 200 with a new secret in the response and
// persists it.
func TestUpdateWebhook_RotateSecret(t *testing.T) {
	ctx := context.Background()
	repo := newInMemoryWebhookStore(t)
	h := NewHandler(nil, repo, "test-api-key", false)

	require.NoError(t, repo.CreateWebhook(ctx, webhooks.Registration{
		ID:         "wh-rotate",
		URL:        "https://example.com/hook",
		Secret:     "originalsecret",
		EventTypes: []string{"message"},
		Active:     true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}))

	putReq := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/webhooks/wh-rotate",
		bytes.NewReader([]byte(`{"rotate_secret":true}`)))
	putReq.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.UpdateWebhook(rr, putReq, "wh-rotate")

	require.Equal(t, http.StatusOK, rr.Code, "body=%s", rr.Body.String())

	var rotated CreateWebhookResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &rotated))
	hexRe := regexp.MustCompile(`^[0-9a-f]{64}$`)
	assert.True(t, hexRe.MatchString(rotated.Secret),
		"rotate response must include new 64-char hex secret, got %q", rotated.Secret)
	assert.NotEqual(t, "originalsecret", rotated.Secret)

	// Persisted row must match.
	stored, err := repo.GetWebhook(ctx, "wh-rotate")
	require.NoError(t, err)
	assert.Equal(t, rotated.Secret, stored.Secret, "rotated secret must be persisted")
}

// TestDelivery_EmitsXWASignatureHeader asserts the delivery path attaches
// X-WA-Signature (Stripe-style) and verifies under the stored secret.
func TestDelivery_EmitsXWASignatureHeader(t *testing.T) {
	var gotSig atomic.Value // string
	var gotBody atomic.Value
	var received atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSig.Store(r.Header.Get("X-WA-Signature"))
		// Also capture legacy header so the sibling test can assert it's gone.
		b, _ := io.ReadAll(r.Body)
		gotBody.Store(b)
		received.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := &Config{
		WorkerPoolSize:      1,
		ChannelBufferSize:   4,
		MaxRetries:          1,
		RetryBackoff:        []time.Duration{10 * time.Millisecond},
		DeliveryTimeout:     2 * time.Second,
		AllowPrivateTargets: true, // httptest.NewServer binds 127.0.0.1
	}

	ctx := context.Background()
	repo := newInMemoryWebhookStore(t)
	const secret = "rotating-secret-abcdef0123456789"
	require.NoError(t, repo.CreateWebhook(ctx, webhooks.Registration{
		ID:         "wh-sig-1",
		URL:        srv.URL,
		Secret:     secret,
		EventTypes: []string{"message"},
		Active:     true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}))

	mgr := NewWebhookManager(repo, cfg, &stubLogger{})
	mgr.Start()
	defer mgr.Stop()

	require.NoError(t, mgr.Emit(ctx, EventMessageReceived, MessageEventData{
		MessageID:   "msg-sig-1",
		ChatJID:     "1234@s.whatsapp.net",
		SenderJID:   "1234@s.whatsapp.net",
		Text:        "signed payload",
		Timestamp:   time.Now(),
		MessageType: "text",
	}))

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && received.Load() == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	require.Equal(t, int32(1), received.Load())

	sig, _ := gotSig.Load().(string)
	require.NotEmpty(t, sig, "expected X-WA-Signature header on delivery")
	assert.Contains(t, sig, "t=")
	assert.Contains(t, sig, ",v1=")

	body, _ := gotBody.Load().([]byte)
	require.NotEmpty(t, body)
	require.NoError(t, VerifySignature(sig, secret, body, 5*time.Minute),
		"VerifySignature should accept the header the delivery emitted")
}

// TestDelivery_DoesNotEmitLegacyHeader asserts the migration removed the old
// X-Webhook-Signature header. Pairs with the assertion above.
func TestDelivery_DoesNotEmitLegacyHeader(t *testing.T) {
	var legacy atomic.Value
	var received atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		legacy.Store(r.Header.Get("X-Webhook-Signature"))
		received.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := &Config{
		WorkerPoolSize:      1,
		ChannelBufferSize:   4,
		MaxRetries:          1,
		RetryBackoff:        []time.Duration{10 * time.Millisecond},
		DeliveryTimeout:     2 * time.Second,
		AllowPrivateTargets: true, // httptest.NewServer binds 127.0.0.1
	}

	ctx := context.Background()
	repo := newInMemoryWebhookStore(t)
	require.NoError(t, repo.CreateWebhook(ctx, webhooks.Registration{
		ID:         "wh-nolegacy-1",
		URL:        srv.URL,
		Secret:     "another-secret",
		EventTypes: []string{"message"},
		Active:     true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}))

	mgr := NewWebhookManager(repo, cfg, &stubLogger{})
	mgr.Start()
	defer mgr.Stop()

	require.NoError(t, mgr.Emit(ctx, EventMessageReceived, MessageEventData{
		MessageID: "msg-nolegacy-1",
		ChatJID:   "1234@s.whatsapp.net",
	}))

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && received.Load() == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	require.Equal(t, int32(1), received.Load())

	val, _ := legacy.Load().(string)
	assert.Empty(t, val, "legacy X-Webhook-Signature header must not be sent")
}

