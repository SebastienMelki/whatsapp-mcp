//go:build integration

package integration

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"

	"whatsapp-mcp/integration/harness"
	"whatsapp-mcp/webhook"
)

// WebhookDelivery captures a received webhook body plus the decoded envelope
// fields needed by category tests (event type, signature header, receive time).
// Raw is the full unmodified request body — pass it to AssertGolden without
// re-marshalling so the byte layout on disk reflects what the manager actually
// emitted.
type WebhookDelivery struct {
	Raw        []byte
	EventType  webhook.EventType
	Signature  string
	ReceivedAt time.Time
}

// WebhookReceiver is an httptest-backed endpoint that accepts webhook
// deliveries from a real webhook.Manager and records them for inspection.
//
// Ban-adjacent deliveries (connection.temp_banned / connection.logged_out /
// connection.connect_failure) trip the wired CircuitBreaker so Wave 3 category
// tests can short-circuit before exhausting the send budget.
//
// The zero value is unusable; construct via NewWebhookReceiver.
type WebhookReceiver struct {
	Server     *httptest.Server
	mu         sync.Mutex
	deliveries []WebhookDelivery
	breaker    *harness.CircuitBreaker
}

// NewWebhookReceiver stands up an httptest.Server bound to breaker. The caller
// is responsible for registering Server.URL with a webhook.Manager (typically
// via the CRUD API in Wave 3 tests) and for calling Close when done.
func NewWebhookReceiver(breaker *harness.CircuitBreaker) *WebhookReceiver {
	wr := &WebhookReceiver{breaker: breaker}
	wr.Server = httptest.NewServer(http.HandlerFunc(wr.handle))
	return wr
}

// handle reads the full request body, decodes the envelope for event-type
// routing, appends a WebhookDelivery under lock, and trips the circuit breaker
// on ban-adjacent events. A 200 is always returned — we never exercise the
// manager's retry path from the receiver side; failures belong in dedicated
// unit tests in webhook/.
func (wr *WebhookReceiver) handle(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "read body: "+err.Error(), http.StatusBadRequest)
		return
	}
	_ = r.Body.Close()

	var envelope struct {
		EventType webhook.EventType `json:"event_type"`
	}
	// Best-effort decode: malformed bodies still get recorded (Raw preserved)
	// so goldens can fail loudly on shape drift rather than silently dropping
	// the delivery.
	_ = json.Unmarshal(raw, &envelope)

	delivery := WebhookDelivery{
		Raw:        raw,
		EventType:  envelope.EventType,
		Signature:  r.Header.Get("X-WA-Signature"),
		ReceivedAt: time.Now(),
	}

	wr.mu.Lock()
	wr.deliveries = append(wr.deliveries, delivery)
	wr.mu.Unlock()

	if wr.breaker != nil {
		switch envelope.EventType {
		case webhook.EventConnectionTempBanned,
			webhook.EventConnectionLoggedOut,
			webhook.EventConnectionConnectFailure:
			wr.breaker.Trip(string(envelope.EventType))
		}
	}

	w.WriteHeader(http.StatusOK)
}

// WaitFor polls the recorded deliveries at 50ms resolution until pred matches
// one of them or timeout elapses. Returns the matching delivery and true on
// success, or a zero-value delivery and false on timeout. Tests must never
// time.Sleep before asserting — use WaitFor so slow networks don't flake the
// suite (RESEARCH Anti-Pattern 2).
func (wr *WebhookReceiver) WaitFor(pred func(WebhookDelivery) bool, timeout time.Duration) (WebhookDelivery, bool) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		wr.mu.Lock()
		for _, d := range wr.deliveries {
			if pred(d) {
				wr.mu.Unlock()
				return d, true
			}
		}
		wr.mu.Unlock()
		time.Sleep(50 * time.Millisecond)
	}
	return WebhookDelivery{}, false
}

// WaitForAfter is identical to WaitFor but only inspects deliveries whose
// index is >= startIdx in the recorded slice. Use this to scope a scan to
// deliveries that arrived after a specific event (e.g. after a reconnect)
// or after a prior subtest, without resetting the receiver's state. Returns
// the matching delivery and true on success, or a zero-value delivery and
// false on timeout.
func (wr *WebhookReceiver) WaitForAfter(startIdx int, pred func(WebhookDelivery) bool, timeout time.Duration) (WebhookDelivery, bool) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		wr.mu.Lock()
		for i := startIdx; i < len(wr.deliveries); i++ {
			if pred(wr.deliveries[i]) {
				d := wr.deliveries[i]
				wr.mu.Unlock()
				return d, true
			}
		}
		wr.mu.Unlock()
		time.Sleep(50 * time.Millisecond)
	}
	return WebhookDelivery{}, false
}

// All returns a copy of the currently-recorded deliveries. Safe to call
// concurrently with handle; the returned slice is decoupled from the
// receiver's internal state.
func (wr *WebhookReceiver) All() []WebhookDelivery {
	wr.mu.Lock()
	defer wr.mu.Unlock()
	out := make([]WebhookDelivery, len(wr.deliveries))
	copy(out, wr.deliveries)
	return out
}

// Close shuts down the underlying httptest.Server. Idempotent in the usual
// httptest sense — calling twice panics, so RequireWhatsApp wires it through
// t.Cleanup exactly once.
func (wr *WebhookReceiver) Close() {
	if wr.Server != nil {
		wr.Server.Close()
	}
}
