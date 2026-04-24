package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"whatsapp-mcp/storage/messaging"
	"whatsapp-mcp/storage/webhooks"

	"github.com/stretchr/testify/require"
)

// TestErrWebhookNotFound_IsWorksAcrossWrap proves the D-7 wrap contract:
// callers at the HTTP boundary classify "not found" via errors.Is instead of
// the fragile strings.Contains(err.Error(), "webhook not found:") pattern this
// plan eliminates. A plain errors.New with the same text must NOT satisfy the
// Is check — this guards against a future repository rewrite accidentally
// regressing to string-only errors and silently breaking the 404 path.
func TestErrWebhookNotFound_IsWorksAcrossWrap(t *testing.T) {
	repo := newInMemoryWebhookStore(t)

	_, err := repo.GetWebhook(context.Background(), "does-not-exist")
	require.Error(t, err)
	require.True(t, errors.Is(err, webhooks.ErrWebhookNotFound),
		"GetWebhook on missing id should wrap ErrWebhookNotFound; got %v", err)

	plain := errors.New("webhook not found: some-id")
	require.False(t, errors.Is(plain, webhooks.ErrWebhookNotFound),
		"plain errors.New with the same text must NOT satisfy errors.Is — "+
			"that would mean we're matching on text, not identity")
}

// TestErrDuplicateURL_Wrapping: the 002 migration doesn't (yet) carry a
// UNIQUE constraint on webhook_registrations.url, so the repository can't
// currently trigger ErrDuplicateURL naturally. We still want the sentinel
// shipped now — the handler wires the 409 path via errors.Is, and a future
// migration that adds the UNIQUE index won't need a plumbing change.
// For today, assert the wrap contract round-trips via %w so callers using
// errors.Is don't get a surprise if/when the repository starts returning it.
func TestErrDuplicateURL_Wrapping(t *testing.T) {
	wrapped := fmt.Errorf("%w: url=%s", webhooks.ErrDuplicateURL, "https://example.com/hook")
	require.True(t, errors.Is(wrapped, webhooks.ErrDuplicateURL))
	require.Contains(t, wrapped.Error(), "https://example.com/hook")
}

// TestErrMessageNotFound_Wrapping: the messaging repo historically returned
// (nil, nil) for not-found lookups. The new sentinel lets callers that DO
// want to distinguish "not found" from other errors do so via errors.Is; the
// nil-return convention is preserved for backward compat, so this test just
// asserts the sentinel exists and round-trips through %w.
func TestErrMessageNotFound_Wrapping(t *testing.T) {
	wrapped := fmt.Errorf("%w: id=abc", messaging.ErrMessageNotFound)
	require.True(t, errors.Is(wrapped, messaging.ErrMessageNotFound))
	require.Contains(t, wrapped.Error(), "id=abc")
}

// TestHandler_GetWebhook_ReturnsNotFound verifies the end-to-end behavior:
// a GET against a nonexistent id returns 404, not 500, after the
// strings.Contains fragility replacement.
func TestHandler_GetWebhook_ReturnsNotFound(t *testing.T) {
	repo := newInMemoryWebhookStore(t)
	h := NewHandler(nil, repo, "test-key", false)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/webhooks/does-not-exist", nil)
	rr := httptest.NewRecorder()
	h.GetWebhook(rr, req, "does-not-exist")

	require.Equal(t, http.StatusNotFound, rr.Code,
		"GET on missing webhook must return 404 via errors.Is, got body=%s", rr.Body.String())

	var body map[string]string
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body))
	require.True(t, strings.Contains(strings.ToLower(body["error"]), "not found"),
		"body should advertise not-found, got %q", body["error"])
}
