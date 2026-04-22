package webhook

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"whatsapp-mcp/storage/webhooks"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDelivery_RefusesBlockedHost proves the delivery-time SSRF guard
// operates end-to-end: a hostile resolver returning an internal IP for a
// public-looking URL must fail with refusing-to-dial and must NOT hit any
// server. Resolver is injected via the test-only newWebhookManagerWithResolver
// seam — no package-var mutation, -race safe.
func TestDelivery_RefusesBlockedHost(t *testing.T) {
	// Poisoned resolver: every host resolves to a private IP.
	badResolver := func(ctx context.Context, host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("10.0.0.1")}, nil
	}

	// Sentinel httptest server used to prove nothing reaches it — any request
	// would flip the flag and fail the test.
	var reached atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := &Config{
		WorkerPoolSize:    1,
		ChannelBufferSize: 10,
		MaxRetries:        1,
		RetryBackoff:      []time.Duration{10 * time.Millisecond},
		DeliveryTimeout:   1 * time.Second,
	}

	repo := newInMemoryWebhookStore(t)
	err := repo.CreateWebhook(context.Background(), webhooks.Registration{
		ID:         "ssrf-webhook-1",
		URL:        "http://evil.example.com/hook",
		EventTypes: []string{"message"},
		Active:     true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	})
	require.NoError(t, err)

	log := &stubLogger{}
	mgr := newWebhookManagerWithResolver(repo, cfg, log, false, badResolver)

	// Exercise deliverWebhook directly via the synchronous TestDelivery path
	// so we can assert on the returned error without worker-loop timing.
	reg, err := repo.GetWebhook(context.Background(), "ssrf-webhook-1")
	require.NoError(t, err)
	require.NotNil(t, reg)

	payload := WebhookPayload{
		ID:        "payload-1",
		EventType: EventMessageReceived,
		Timestamp: time.Now(),
		Data:      MessageEventData{MessageID: "m1"},
	}

	derr := mgr.TestDelivery(*reg, payload)
	require.Error(t, derr)
	assert.Contains(t, derr.Error(), "refusing to dial",
		"expected SSRF guard to refuse dial, got: %v", derr)
	assert.False(t, reached.Load(), "sentinel server must not receive any request")
}

// TestDelivery_AllowsPrivateWhenFlagSet verifies the AllowPrivateTargets
// escape hatch: with cfg.AllowPrivateTargets=true, NewWebhookManager
// constructs a client that will dial 127.0.0.1. An httptest.Server on
// loopback receives the POST. (Plan 04-06 migrated the flag off
// WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS into config.WebhookConfig.)
func TestDelivery_AllowsPrivateWhenFlagSet(t *testing.T) {
	var reached atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := &Config{
		WorkerPoolSize:      1,
		ChannelBufferSize:   10,
		MaxRetries:          1,
		RetryBackoff:        []time.Duration{10 * time.Millisecond},
		DeliveryTimeout:     2 * time.Second,
		AllowPrivateTargets: true, // escape hatch under test
	}

	repo := newInMemoryWebhookStore(t)
	err := repo.CreateWebhook(context.Background(), webhooks.Registration{
		ID:         "ssrf-webhook-2",
		URL:        srv.URL,
		EventTypes: []string{"message"},
		Active:     true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	})
	require.NoError(t, err)

	log := &stubLogger{}
	// NewWebhookManager reads the env flag and wires the real default resolver.
	mgr := NewWebhookManager(repo, cfg, log)

	// WARN log must have been emitted at construction time.
	log.mu.Lock()
	warnSeen := false
	for _, line := range log.lines {
		if strings.Contains(line, "WARN") && strings.Contains(line, "WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS") {
			warnSeen = true
			break
		}
	}
	log.mu.Unlock()
	assert.True(t, warnSeen, "expected WARN log when allow-private flag is enabled; got lines=%v", log.lines)

	reg, err := repo.GetWebhook(context.Background(), "ssrf-webhook-2")
	require.NoError(t, err)
	require.NotNil(t, reg)

	payload := WebhookPayload{
		ID:        "payload-2",
		EventType: EventMessageReceived,
		Timestamp: time.Now(),
		Data:      MessageEventData{MessageID: "m2"},
	}

	derr := mgr.TestDelivery(*reg, payload)
	require.NoError(t, derr, "delivery to loopback should succeed with allow-private flag set")
	assert.True(t, reached.Load(), "loopback sentinel server should have received the POST")
}
