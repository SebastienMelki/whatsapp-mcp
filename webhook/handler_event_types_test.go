package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestHandler_Create_EventTypes is the HTTP-level regression test for
// validateEventTypes. Prior to 04-02 the hardcoded supportedEventTypes map
// ({"message": true}) caused a POST /api/webhooks with event_types=
// ["message.received"] to return HTTP 400 — breaking any consumer that
// filtered by full EventType value. Plan 04-03 cannot emit message.received /
// message.sent without this validator accepting them.
func TestHandler_Create_EventTypes(t *testing.T) {
	tests := []struct {
		name              string
		eventTypes        []string
		wantStatus        int
		wantBodyContains  string // substring expected in 400 response bodies
		wantBodyAbsent    string // substring that must NOT appear in 200 bodies
		includeInBodyCheck bool
	}{
		{
			name:       "full EventType message.received accepted (previously 400)",
			eventTypes: []string{"message.received"},
			wantStatus: http.StatusCreated,
		},
		{
			name:       "full EventType message.sent accepted",
			eventTypes: []string{"message.sent"},
			wantStatus: http.StatusCreated,
		},
		{
			name:       "bare category message still accepted (WEBHOOK-08 backward compat)",
			eventTypes: []string{"message"},
			wantStatus: http.StatusCreated,
		},
		{
			name:               "unknown category receipt.delivered rejected",
			eventTypes:         []string{"receipt.delivered"},
			wantStatus:         http.StatusBadRequest,
			wantBodyContains:   "receipt.delivered",
			includeInBodyCheck: true,
		},
		{
			name:               "bogus.type rejected",
			eventTypes:         []string{"bogus.type"},
			wantStatus:         http.StatusBadRequest,
			wantBodyContains:   "bogus.type",
			includeInBodyCheck: true,
		},
		{
			name:               "empty string rejected",
			eventTypes:         []string{""},
			wantStatus:         http.StatusBadRequest,
			wantBodyContains:   "empty event type",
			includeInBodyCheck: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := newInMemoryWebhookStore(t)
			h := NewHandler(nil, repo, "test-api-key", false)

			body := mustJSON(t, CreateWebhookRequest{
				URL:        "https://example.com/hook",
				EventTypes: tc.eventTypes,
			})
			req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/webhooks", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rr := httptest.NewRecorder()

			h.CreateWebhook(rr, req)

			assert.Equal(t, tc.wantStatus, rr.Code, "body=%s", rr.Body.String())
			if tc.includeInBodyCheck {
				assert.Contains(t, rr.Body.String(), tc.wantBodyContains,
					"400 response body should echo the rejected value")
			}
		})
	}
}

// TestHandler_Create_EventTypes_EmptySliceUsesDefault confirms that an empty
// event_types slice is replaced with the default ["message"] (unchanged from
// current behavior). This test guards against a regression where the
// knownEventTypes() refactor accidentally breaks the default path.
func TestHandler_Create_EventTypes_EmptySliceUsesDefault(t *testing.T) {
	repo := newInMemoryWebhookStore(t)
	h := NewHandler(nil, repo, "test-api-key", false)

	body := mustJSON(t, CreateWebhookRequest{
		URL:        "https://example.com/hook",
		EventTypes: []string{},
	})
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/webhooks", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()

	h.CreateWebhook(rr, req)

	require.Equal(t, http.StatusCreated, rr.Code, "body=%s", rr.Body.String())

	var resp WebhookResponse
	require.NoError(t, json.NewDecoder(rr.Body).Decode(&resp))
	assert.Equal(t, []string{"message"}, resp.EventTypes,
		"empty event_types must be defaulted to [\"message\"]")
}

// TestKnownEventTypes_DerivesFromTypedConstants verifies the allow-list is
// sourced from the typed EventType constants rather than a hardcoded map.
// Phase 5 will add new constants to events.go and expect knownEventTypes()
// to pick them up without a handler edit.
func TestKnownEventTypes_DerivesFromTypedConstants(t *testing.T) {
	got := knownEventTypes()

	// Full EventType values present.
	assert.True(t, got[string(EventMessageReceived)], "missing EventMessageReceived wire value")
	assert.True(t, got[string(EventMessageSent)], "missing EventMessageSent wire value")

	// Category present (WEBHOOK-08 backward compat — bare "message" filter
	// must continue to validate).
	assert.True(t, got["message"], "missing bare category 'message' for prefix filter compat")

	// Bogus keys absent.
	assert.False(t, got["bogus.type"], "bogus.type should not be in allow-list")
	assert.False(t, got["receipt.delivered"], "receipt.delivered must not leak in until Phase 5 adds the constant")
}

// TestValidateEventTypes_ErrorMessage pins the operator-facing error shape:
// it must echo the rejected value AND list the full allowed set in
// deterministic order.
func TestValidateEventTypes_ErrorMessage(t *testing.T) {
	err := validateEventTypes([]string{"bogus.type"})
	require.Error(t, err)

	msg := err.Error()
	assert.Contains(t, msg, "bogus.type", "error must echo rejected value")
	assert.Contains(t, msg, "message", "error must list 'message' in allowed set")
	assert.Contains(t, msg, "message.received", "error must list full EventType values too")
	assert.Contains(t, msg, "message.sent")

	// Deterministic ordering: "message" < "message.received" < "message.sent".
	iMsg := strings.Index(msg, "message")
	iRecv := strings.Index(msg, "message.received")
	iSent := strings.Index(msg, "message.sent")
	require.Less(t, iMsg, iRecv, "allowed set must be alphabetically sorted")
	require.Less(t, iRecv, iSent, "allowed set must be alphabetically sorted")
}

// mustJSON marshals v to JSON or fails the test.
func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}
