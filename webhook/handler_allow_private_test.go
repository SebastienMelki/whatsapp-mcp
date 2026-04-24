package webhook

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestHandler_Create_RespectsAllowPrivateTargets guards against regressing the
// fix for the gap surfaced in Phase 04 UAT: validateURL previously rejected
// loopback/private targets at registration time regardless of the
// AllowPrivateTargets flag, making the documented local-dev escape hatch
// unusable.
func TestHandler_Create_RespectsAllowPrivateTargets(t *testing.T) {
	tests := []struct {
		name         string
		allowPrivate bool
		url          string
		wantStatus   int
	}{
		{"loopback rejected by default", false, "http://127.0.0.1:9999/hook", http.StatusBadRequest},
		{"loopback allowed when flag set", true, "http://127.0.0.1:9999/hook", http.StatusCreated},
		{"rfc1918 rejected by default", false, "http://10.0.0.1/hook", http.StatusBadRequest},
		{"rfc1918 allowed when flag set", true, "http://10.0.0.1/hook", http.StatusCreated},
		{"localhost reserved-host rejected even with flag", true, "http://localhost/hook", http.StatusBadRequest},
		{"cloud metadata reserved-host rejected even with flag", true, "http://metadata.google.internal/hook", http.StatusBadRequest},
		{"bad scheme rejected even with flag", true, "ftp://127.0.0.1/hook", http.StatusBadRequest},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := newInMemoryWebhookStore(t)
			h := NewHandler(nil, repo, "test-api-key", tc.allowPrivate)

			body := mustJSON(t, CreateWebhookRequest{
				URL:        tc.url,
				EventTypes: []string{"message"},
			})
			req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/webhooks", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rr := httptest.NewRecorder()

			h.CreateWebhook(rr, req)

			assert.Equal(t, tc.wantStatus, rr.Code, "body=%s", rr.Body.String())
		})
	}

	// Sanity check: flag field wired through NewHandler.
	repo := newInMemoryWebhookStore(t)
	require.True(t, NewHandler(nil, repo, "k", true).allowPrivate)
	require.False(t, NewHandler(nil, repo, "k", false).allowPrivate)
}
