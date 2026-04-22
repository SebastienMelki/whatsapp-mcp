package webhook

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"whatsapp-mcp/storage/storetest"
	"whatsapp-mcp/storage/webhooks"
	"whatsapp-mcp/whatsapp"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// installSlogBuffer swaps slog.Default() with a text handler writing to the
// returned buffer. The buffer's lines capture every log emission until the
// test cleanup restores the prior default.
//
// buf.Read accesses are guarded by the handler's internal writer lock; we
// additionally serialise test-side reads via mu because the race detector
// flags concurrent buf.Bytes() vs handler writes.
func installSlogBuffer(t *testing.T) (*bytes.Buffer, *sync.Mutex) {
	t.Helper()
	prev := slog.Default()
	buf := &bytes.Buffer{}
	var mu sync.Mutex
	slog.SetDefault(slog.New(slog.NewTextHandler(lockedWriter{buf: buf, mu: &mu}, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return buf, &mu
}

type lockedWriter struct {
	buf *bytes.Buffer
	mu  *sync.Mutex
}

func (lw lockedWriter) Write(p []byte) (int, error) {
	lw.mu.Lock()
	defer lw.mu.Unlock()
	n, err := lw.buf.Write(p)
	if err != nil {
		return n, fmt.Errorf("lockedWriter buf write: %w", err)
	}
	return n, nil
}

// TestDelivery_LogsCorrelationID end-to-end verifies that a correlation id set
// on the dispatch ctx survives the deliveryTask -> worker goroutine boundary
// (Pitfall 6) and appears as a "correlation_id=..." attribute on every log
// line emitted by deliverWebhook.
func TestDelivery_LogsCorrelationID(t *testing.T) {
	repo := webhooks.NewRepository(storetest.NewTestDB(t))

	var delivered atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		delivered.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	cfg := &Config{
		MaxRetries:          1,
		DeliveryTimeout:     2 * time.Second,
		WorkerPoolSize:      1,
		ChannelBufferSize:   8,
		AllowPrivateTargets: true, // httptest.NewServer binds to 127.0.0.1
		RetryBackoff:        []time.Duration{0},
	}
	slog.SetDefault(slog.Default()) // no-op, ensure any prior test left a handler
	buf, mu := installSlogBuffer(t)

	mgr := NewWebhookManager(repo, cfg, &stubLogger{})
	mgr.Start()
	t.Cleanup(mgr.Stop)

	reg := webhooks.Registration{
		ID:         "wh-correlation",
		URL:        srv.URL,
		EventTypes: []string{"message"},
		Active:     true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	require.NoError(t, repo.CreateWebhook(context.Background(), reg))

	const wantID = "corr-test-abc-123"
	ctx := whatsapp.WithCorrelationID(context.Background(), wantID)
	require.NoError(t, mgr.Emit(ctx, EventMessageReceived, MessageEventData{MessageID: "m1", ChatJID: "c@s.whatsapp.net", Text: "hi"}))

	// Wait for delivery to complete (bounded).
	deadline := time.Now().Add(3 * time.Second)
	for !delivered.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	assert.True(t, delivered.Load(), "webhook server never received POST")

	// Allow the "webhook delivered" log line to flush.
	time.Sleep(50 * time.Millisecond)

	mu.Lock()
	got := buf.String()
	mu.Unlock()

	assert.Contains(t, got, "correlation_id="+wantID, "delivery log line must carry the ingress correlation id")
	assert.Contains(t, got, "delivering webhook", "expected structured delivery start line")
	// At least one of the structured slog lines must reference webhook_id.
	assert.True(t, strings.Contains(got, "webhook_id=wh-correlation"), "expected webhook_id attribute in delivery logs")
}
