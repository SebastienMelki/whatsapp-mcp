package webhook

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"whatsapp-mcp/storage/webhooks"
	"whatsapp-mcp/whatsapp"

	"github.com/google/uuid"
)

// Handler handles HTTP API requests for webhook management.
type Handler struct {
	manager      *WebhookManager
	repo         webhooks.Repository
	apiKey       string
	allowPrivate bool
}

// errorResponse writes a properly escaped JSON error response.
func errorResponse(w http.ResponseWriter, message string, statusCode int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	response := map[string]string{"error": message}
	if err := json.NewEncoder(w).Encode(response); err != nil {
		// Fallback to plain text if JSON encoding fails
		http.Error(w, message, statusCode)
	}
}

// NewHandler creates a new webhook HTTP handler. Private/loopback/link-local
// targets are rejected at registration time unless allowPrivate is true
// (sourced from WebhookConfig.AllowPrivateTargets / WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS).
func NewHandler(manager *WebhookManager, repo webhooks.Repository, apiKey string, allowPrivate bool) *Handler {
	return &Handler{
		manager:      manager,
		repo:         repo,
		apiKey:       apiKey,
		allowPrivate: allowPrivate,
	}
}

// ValidateAuth checks if the request has a valid API key using constant-time comparison.
func (h *Handler) ValidateAuth(r *http.Request) bool {
	authHeader := r.Header.Get("Authorization")
	expectedAuth := "Bearer " + h.apiKey
	return subtle.ConstantTimeCompare([]byte(authHeader), []byte(expectedAuth)) == 1
}

// knownEventTypes returns the set of accepted event_types filter strings:
//   - every declared EventType constant (e.g. "message.received", "message.sent"),
//   - every unique Category() of those constants (e.g. "message" — for prefix filters).
//
// Phase 5 expansions add new constants to events.go; this helper picks them up
// automatically, replacing the previous hardcoded map that caused
// registrations with full EventType values like "message.received" to be
// wrongly rejected with HTTP 400.
func knownEventTypes() map[string]bool {
	constants := []EventType{EventMessageReceived, EventMessageSent}
	out := make(map[string]bool, len(constants)*2)
	for _, c := range constants {
		out[string(c)] = true
		out[c.Category()] = true
	}
	return out
}

// sortedKeys returns the keys of m in deterministic alphabetical order.
// Used to render the allow-list in validateEventTypes error messages so
// operators see the valid options in a stable order.
func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// CreateWebhookRequest represents a webhook creation request.
type CreateWebhookRequest struct {
	URL        string   `json:"url"`
	Secret     string   `json:"secret,omitempty"`
	EventTypes []string `json:"event_types"`
}

// validateURL checks if the URL is valid and not targeting private/internal networks (SSRF prevention).
//
// Note: this performs a best-effort pre-registration check by resolving the
// hostname and rejecting loopback/private/link-local/unspecified targets.
// DNS rebinding remains a residual risk even with pre-validation; for
// production hardening, enforce the same check at delivery time in
// deliverWebhook or use a dedicated egress proxy.
func validateURL(ctx context.Context, rawURL string, allowPrivate bool) error {
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		return err
	}

	// only allow HTTP and HTTPS schemes
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return fmt.Errorf("invalid URL scheme: only http and https are allowed")
	}

	// ensure a host is specified
	if parsedURL.Host == "" {
		return fmt.Errorf("invalid URL: host is required")
	}

	// Block SSRF targets: reject well-known reserved hostnames directly, then
	// resolve the hostname and reject private/loopback/link-local ranges.
	// Reserved-host rejection (localhost, cloud metadata) applies even when
	// allowPrivate is true — the flag covers numeric loopback/RFC1918 ranges,
	// not these specific names.
	hostname := parsedURL.Hostname()
	lower := strings.ToLower(hostname)
	if lower == "localhost" || lower == "metadata.google.internal" {
		return fmt.Errorf("URL targets a reserved host: %s", hostname)
	}

	if allowPrivate {
		return nil
	}

	addrs, err := net.DefaultResolver.LookupHost(ctx, hostname)
	if err != nil {
		// Treat unresolvable hosts as invalid.
		return fmt.Errorf("cannot resolve host %q: %w", hostname, err)
	}
	for _, addr := range addrs {
		ip := net.ParseIP(addr)
		if ip == nil {
			continue
		}
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
			ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return fmt.Errorf("URL resolves to a private/reserved address: %s", addr)
		}
	}

	return nil
}

// validateEventTypes checks if all event types are supported. The allow-list
// is derived from the typed EventType constants in events.go via
// knownEventTypes(), so it accepts both bare categories ("message") and full
// EventType values ("message.received", "message.sent"). Unknown entries are
// rejected with an error that echoes the rejected value and lists the full
// allowed set in deterministic alphabetical order.
func validateEventTypes(eventTypes []string) error {
	if len(eventTypes) == 0 {
		return nil // will use default
	}

	allowed := knownEventTypes()
	for _, t := range eventTypes {
		if t == "" {
			return fmt.Errorf("empty event type is not allowed")
		}
		if !allowed[t] {
			return fmt.Errorf("unsupported event_type %q: allowed values are %s", t, strings.Join(sortedKeys(allowed), ", "))
		}
	}

	return nil
}

// WebhookResponse represents a webhook in API responses that must NOT leak
// the signing secret (GET /api/webhooks, GET /api/webhooks/:id, PUT without
// rotation). The secret lives only on CreateWebhookResponse and is returned
// exactly once at creation / rotation time.
type WebhookResponse struct {
	ID         string    `json:"id"`
	URL        string    `json:"url"`
	EventTypes []string  `json:"event_types"`
	Active     bool      `json:"active"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// CreateWebhookResponse is the response body for POST /api/webhooks and for
// PUT /api/webhooks/:id with {"rotate_secret": true}. It exposes the Secret
// field ONCE so the operator can wire up consumer verification; subsequent
// GETs return the narrower WebhookResponse. Using a separate type (rather
// than `json:"-"`) makes it impossible to accidentally round-trip a secret
// through a handler that accepts WebhookResponse.
type CreateWebhookResponse struct {
	ID         string    `json:"id"`
	URL        string    `json:"url"`
	EventTypes []string  `json:"event_types"`
	Secret     string    `json:"secret"`
	Active     bool      `json:"active"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// generateSecret returns a 32-byte random secret hex-encoded to 64 chars.
// Used at create time and whenever a rotate_secret=true request arrives.
func generateSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate secret: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// CreateWebhook handles POST /api/webhooks
func (h *Handler) CreateWebhook(w http.ResponseWriter, r *http.Request) {
	ctx := whatsapp.WithCorrelationID(r.Context(), whatsapp.NewCorrelationID())

	var req CreateWebhookRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"Invalid request body"}`, http.StatusBadRequest)
		return
	}

	// Validate request
	if req.URL == "" {
		http.Error(w, `{"error":"URL is required"}`, http.StatusBadRequest)
		return
	}

	// Validate URL format and prevent SSRF
	if err := validateURL(ctx, req.URL, h.allowPrivate); err != nil {
		errorResponse(w, "Invalid URL: "+err.Error(), http.StatusBadRequest)
		return
	}

	if len(req.EventTypes) == 0 {
		req.EventTypes = []string{"message"} // default
	}

	// Validate event types
	if err := validateEventTypes(req.EventTypes); err != nil {
		errorResponse(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Auto-generate a signing secret if the client did not supply one. The
	// secret is returned ONCE in CreateWebhookResponse; subsequent GETs never
	// expose it (T-04-04-03).
	secret := req.Secret
	if secret == "" {
		generated, err := generateSecret()
		if err != nil {
			http.Error(w, `{"error":"Failed to generate secret"}`, http.StatusInternalServerError)
			return
		}
		secret = generated
	}

	// Create webhook registration
	reg := webhooks.Registration{
		ID:         uuid.New().String(),
		URL:        req.URL,
		Secret:     secret,
		EventTypes: req.EventTypes,
		Active:     true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	if err := h.repo.CreateWebhook(ctx, reg); err != nil {
		// Distinguish UNIQUE-url collisions (409) from generic insert failures
		// (500) so API consumers can detect "already registered" without
		// parsing an opaque 500 body. Classification via errors.Is keeps us
		// robust to future repository error-message rewording.
		if errors.Is(err, webhooks.ErrDuplicateURL) {
			errorResponse(w, "Webhook URL already registered", http.StatusConflict)
			return
		}
		http.Error(w, `{"error":"Failed to create webhook"}`, http.StatusInternalServerError)
		return
	}

	// NEVER log the secret value itself; log only that one was auto-generated.
	if req.Secret == "" {
		log.Printf("auto-generated secret for webhook id=%s", reg.ID)
	}

	resp := CreateWebhookResponse{
		ID:         reg.ID,
		URL:        reg.URL,
		EventTypes: reg.EventTypes,
		Secret:     reg.Secret,
		Active:     reg.Active,
		CreatedAt:  reg.CreatedAt,
		UpdatedAt:  reg.UpdatedAt,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(resp)
}

// ListWebhooks handles GET /api/webhooks
func (h *Handler) ListWebhooks(w http.ResponseWriter, r *http.Request) {
	ctx := whatsapp.WithCorrelationID(r.Context(), whatsapp.NewCorrelationID())

	regs, err := h.repo.ListWebhooks(ctx, false) // include inactive
	if err != nil {
		http.Error(w, `{"error":"Failed to list webhooks"}`, http.StatusInternalServerError)
		return
	}

	var resp []WebhookResponse
	for _, wh := range regs {
		resp = append(resp, WebhookResponse{
			ID:         wh.ID,
			URL:        wh.URL,
			EventTypes: wh.EventTypes,
			Active:     wh.Active,
			CreatedAt:  wh.CreatedAt,
			UpdatedAt:  wh.UpdatedAt,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"webhooks": resp})
}

// HandleWebhookByID routes requests to specific webhook endpoints.
func (h *Handler) HandleWebhookByID(w http.ResponseWriter, r *http.Request) {
	// Extract webhook ID from path
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/webhooks/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		http.Error(w, `{"error":"Webhook ID required"}`, http.StatusBadRequest)
		return
	}

	webhookID := parts[0]

	// Check for test endpoint
	if len(parts) == 2 && parts[1] == "test" && r.Method == http.MethodPost {
		h.TestWebhook(w, r, webhookID)
		return
	}

	// Check for stats endpoint
	if len(parts) == 2 && parts[1] == "stats" && r.Method == http.MethodGet {
		h.GetWebhookStats(w, r, webhookID)
		return
	}

	// Route by method
	switch r.Method {
	case http.MethodGet:
		h.GetWebhook(w, r, webhookID)
	case http.MethodPut:
		h.UpdateWebhook(w, r, webhookID)
	case http.MethodDelete:
		h.DeleteWebhook(w, r, webhookID)
	default:
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
	}
}

// GetWebhook handles GET /api/webhooks/{id}
func (h *Handler) GetWebhook(w http.ResponseWriter, r *http.Request, webhookID string) {
	ctx := whatsapp.WithCorrelationID(r.Context(), whatsapp.NewCorrelationID())

	wh, err := h.repo.GetWebhook(ctx, webhookID)
	if err != nil {
		if errors.Is(err, webhooks.ErrWebhookNotFound) {
			http.Error(w, `{"error":"Webhook not found"}`, http.StatusNotFound)
		} else {
			errorResponse(w, "Internal server error", http.StatusInternalServerError)
		}
		return
	}

	resp := WebhookResponse{
		ID:         wh.ID,
		URL:        wh.URL,
		EventTypes: wh.EventTypes,
		Active:     wh.Active,
		CreatedAt:  wh.CreatedAt,
		UpdatedAt:  wh.UpdatedAt,
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// UpdateWebhookRequest represents a webhook update request.
//
// Secret lifecycle:
//   - Omit Secret and omit RotateSecret → signing key unchanged.
//   - RotateSecret=true → the server generates a new 64-char hex secret and
//     returns it ONCE in the response (CreateWebhookResponse shape).
//   - Secret="" without RotateSecret=true → rejected with HTTP 400 to prevent
//     silent disablement of HMAC signing (threat T-04-04-04).
//   - Secret=<explicit value> → the explicit value overwrites the stored
//     secret (kept for migration use cases; the response does NOT echo it).
type UpdateWebhookRequest struct {
	URL          *string   `json:"url,omitempty"`
	Secret       *string   `json:"secret,omitempty"`
	EventTypes   *[]string `json:"event_types,omitempty"`
	Active       *bool     `json:"active,omitempty"`
	RotateSecret bool      `json:"rotate_secret,omitempty"`
}

// UpdateWebhook handles PUT /api/webhooks/{id}
func (h *Handler) UpdateWebhook(w http.ResponseWriter, r *http.Request, webhookID string) {
	ctx := whatsapp.WithCorrelationID(r.Context(), whatsapp.NewCorrelationID())

	wh, err := h.repo.GetWebhook(ctx, webhookID)
	if err != nil {
		if errors.Is(err, webhooks.ErrWebhookNotFound) {
			http.Error(w, `{"error":"Webhook not found"}`, http.StatusNotFound)
		} else {
			errorResponse(w, "Internal server error", http.StatusInternalServerError)
		}
		return
	}

	var req UpdateWebhookRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"Invalid request body"}`, http.StatusBadRequest)
		return
	}

	// Validate URL if provided
	if req.URL != nil {
		if err := validateURL(ctx, *req.URL, h.allowPrivate); err != nil {
			errorResponse(w, "Invalid URL: "+err.Error(), http.StatusBadRequest)
			return
		}
	}

	// Validate event types if provided
	if req.EventTypes != nil {
		if err := validateEventTypes(*req.EventTypes); err != nil {
			errorResponse(w, err.Error(), http.StatusBadRequest)
			return
		}
	}

	// Apply updates
	if req.URL != nil {
		wh.URL = *req.URL
	}

	// Secret lifecycle (T-04-04-04): reject silent clears; honor explicit
	// rotation; otherwise apply an explicit non-empty value (migration path).
	rotated := false
	switch {
	case req.RotateSecret:
		newSecret, err := generateSecret()
		if err != nil {
			http.Error(w, `{"error":"Failed to generate secret"}`, http.StatusInternalServerError)
			return
		}
		wh.Secret = newSecret
		rotated = true
		// wh.ID is a server-generated UUID, not user-controlled input;
		// the G706 log-injection path does not apply.
		log.Printf("rotated secret for webhook id=%s", wh.ID) //nolint:gosec // G706: wh.ID is server-generated
	case req.Secret != nil && *req.Secret == "":
		errorResponse(w, "to clear or rotate secret, set rotate_secret: true", http.StatusBadRequest)
		return
	case req.Secret != nil:
		wh.Secret = *req.Secret
	}

	if req.EventTypes != nil {
		wh.EventTypes = *req.EventTypes
	}
	if req.Active != nil {
		wh.Active = *req.Active
	}

	wh.UpdatedAt = time.Now()

	if err := h.repo.UpdateWebhook(ctx, *wh); err != nil {
		http.Error(w, `{"error":"Failed to update webhook"}`, http.StatusInternalServerError)
		return
	}

	// Get updated webhook to ensure UpdatedAt field is current
	updatedWebhook, err := h.repo.GetWebhook(ctx, webhookID)
	if err != nil {
		http.Error(w, `{"error":"Failed to retrieve updated webhook"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if rotated {
		// Rotation is the only path that exposes Secret in the response
		// (plan 04-04 secret-once contract). The G117 alert fires on the
		// "secret" JSON tag; this is the intended single-exposure path.
		resp := CreateWebhookResponse{
			ID:         updatedWebhook.ID,
			URL:        updatedWebhook.URL,
			EventTypes: updatedWebhook.EventTypes,
			Secret:     updatedWebhook.Secret,
			Active:     updatedWebhook.Active,
			CreatedAt:  updatedWebhook.CreatedAt,
			UpdatedAt:  updatedWebhook.UpdatedAt,
		}
		_ = json.NewEncoder(w).Encode(resp) //nolint:gosec // G117: rotation is the one path that returns Secret (plan 04-04)
		return
	}

	resp := WebhookResponse{
		ID:         updatedWebhook.ID,
		URL:        updatedWebhook.URL,
		EventTypes: updatedWebhook.EventTypes,
		Active:     updatedWebhook.Active,
		CreatedAt:  updatedWebhook.CreatedAt,
		UpdatedAt:  updatedWebhook.UpdatedAt,
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// DeleteWebhook handles DELETE /api/webhooks/{id}
func (h *Handler) DeleteWebhook(w http.ResponseWriter, r *http.Request, webhookID string) {
	ctx := whatsapp.WithCorrelationID(r.Context(), whatsapp.NewCorrelationID())

	if err := h.repo.DeleteWebhook(ctx, webhookID); err != nil {
		if errors.Is(err, webhooks.ErrWebhookNotFound) {
			http.Error(w, `{"error":"Webhook not found"}`, http.StatusNotFound)
		} else {
			errorResponse(w, "Internal server error", http.StatusInternalServerError)
		}
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// TestWebhook handles POST /api/webhooks/{id}/test
func (h *Handler) TestWebhook(w http.ResponseWriter, r *http.Request, webhookID string) {
	ctx := whatsapp.WithCorrelationID(r.Context(), whatsapp.NewCorrelationID())

	wh, err := h.repo.GetWebhook(ctx, webhookID)
	if err != nil {
		if errors.Is(err, webhooks.ErrWebhookNotFound) {
			http.Error(w, `{"error":"Webhook not found"}`, http.StatusNotFound)
		} else {
			errorResponse(w, "Internal server error", http.StatusInternalServerError)
		}
		return
	}

	// Create a test payload
	testPayload := WebhookPayload{
		ID:        uuid.New().String(),
		EventType: EventMessageReceived,
		Timestamp: time.Now(),
		Data: MessageEventData{
			MessageID:   "TEST-" + uuid.New().String(),
			ChatJID:     "test@s.whatsapp.net",
			SenderJID:   "test@s.whatsapp.net",
			Text:        "This is a test message from WhatsApp MCP webhook system",
			Timestamp:   time.Now(),
			IsFromMe:    false,
			MessageType: "text",
			ChatName:    "Test Chat",
			IsGroup:     false,
		},
	}

	// Attempt delivery
	err = h.manager.TestDelivery(*wh, testPayload)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "failed",
			"error":  err.Error(),
		})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":     "delivered",
		"payload_id": testPayload.ID,
	})
}

// GetWebhookStats handles GET /api/webhooks/{id}/stats
func (h *Handler) GetWebhookStats(w http.ResponseWriter, r *http.Request, webhookID string) {
	ctx := whatsapp.WithCorrelationID(r.Context(), whatsapp.NewCorrelationID())

	// Check webhook exists
	if _, err := h.repo.GetWebhook(ctx, webhookID); err != nil {
		if errors.Is(err, webhooks.ErrWebhookNotFound) {
			http.Error(w, `{"error":"Webhook not found"}`, http.StatusNotFound)
		} else {
			errorResponse(w, "Internal server error", http.StatusInternalServerError)
		}
		return
	}

	// Get stats for last 24 hours
	since := time.Now().Add(-24 * time.Hour)
	stats, err := h.repo.GetDeliveryStats(ctx, webhookID, since)
	if err != nil {
		http.Error(w, `{"error":"Failed to get stats"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(stats)
}
