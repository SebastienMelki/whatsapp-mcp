package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"whatsapp-mcp/storage/webhooks"
	"whatsapp-mcp/whatsapp"
)

// deliverWebhook sends a webhook payload via HTTP POST with retry logic.
//
// ctx carries the correlation id for this delivery (stashed on deliveryTask
// by dispatch and reattached by worker — Pitfall 6). Cancellation of the
// underlying manager ctx is propagated via the child ctx passed in, so
// Stop() still cancels in-flight POSTs (D-16).
func (m *WebhookManager) deliverWebhook(ctx context.Context, webhook webhooks.Registration, payload WebhookPayload, attempt int) error {
	logger := whatsapp.FromContext(ctx)
	logger.Info("delivering webhook",
		slog.String("webhook_id", webhook.ID),
		slog.String("payload_id", payload.ID),
		slog.Int("attempt", attempt),
		// TODO(plan-04-08): wrap with redactURL before logging.
		slog.String("url", webhook.URL),
	)

	// Serialize payload to JSON
	jsonData, err := json.Marshal(payload)
	if err != nil {
		return m.recordFailure(ctx, webhook, payload, attempt, 0, fmt.Errorf("failed to marshal payload: %w", err))
	}

	// Create HTTP request bound to the per-delivery ctx so Stop() (which
	// cancels m.ctx, the parent of ctx) can cancel in-flight POSTs (D-16)
	// instead of waiting for httpClient.Timeout.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhook.URL, bytes.NewBuffer(jsonData))
	if err != nil {
		return m.recordFailure(ctx, webhook, payload, attempt, 0, fmt.Errorf("failed to create request: %w", err))
	}

	// Set headers
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "WhatsApp-MCP-Webhook/1.0")
	req.Header.Set("X-Webhook-ID", webhook.ID)
	req.Header.Set("X-Event-ID", payload.ID)

	// Attach Stripe-style HMAC signature if a secret is configured.
	// The canonical signing input is "<unix>." + raw body bytes; see
	// docs/webhook-signing.md for consumer verifier examples in Go, Node, and
	// Python.
	if webhook.Secret != "" {
		req.Header.Set("X-WA-Signature", SignPayload(jsonData, webhook.Secret, time.Now()))
	}

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return m.recordFailure(ctx, webhook, payload, attempt, 0, fmt.Errorf("request failed: %w", err))
	}
	defer resp.Body.Close()

	// Check status code
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Read response body only for error reporting (with 1MB limit to prevent memory exhaustion)
		limitedReader := io.LimitReader(resp.Body, 1024*1024)
		body, _ := io.ReadAll(limitedReader)
		return m.recordFailure(ctx, webhook, payload, attempt, resp.StatusCode,
			fmt.Errorf("unexpected status code %d: %s", resp.StatusCode, string(body)))
	}

	// Success!
	logger.Info("webhook delivered",
		slog.String("webhook_id", webhook.ID),
		slog.String("payload_id", payload.ID),
		slog.Int("status", resp.StatusCode),
	)

	// Record successful delivery
	deliveryAttempt := webhooks.DeliveryAttempt{
		WebhookID:     webhook.ID,
		PayloadID:     payload.ID,
		EventType:     string(payload.EventType),
		AttemptNumber: attempt,
		StatusCode:    resp.StatusCode,
		Success:       true,
		AttemptedAt:   time.Now(),
	}

	if err := m.repo.RecordDelivery(ctx, deliveryAttempt); err != nil {
		logger.Warn("failed to record successful delivery", slog.String("error", err.Error()))
	}

	return nil
}

// recordFailure logs a failed delivery attempt. ctx carries the correlation
// id set by the worker (Pitfall 6) so the failure line shares the
// correlation_id attribute with the delivery attempt log line.
func (m *WebhookManager) recordFailure(ctx context.Context, webhook webhooks.Registration, payload WebhookPayload, attempt int, statusCode int, err error) error {
	logger := whatsapp.FromContext(ctx)
	logger.Error("webhook delivery failed",
		slog.String("webhook_id", webhook.ID),
		slog.String("payload_id", payload.ID),
		slog.Int("attempt", attempt),
		slog.String("error", err.Error()),
	)

	deliveryAttempt := webhooks.DeliveryAttempt{
		WebhookID:     webhook.ID,
		PayloadID:     payload.ID,
		EventType:     string(payload.EventType),
		AttemptNumber: attempt,
		StatusCode:    statusCode,
		Success:       false,
		Error:         err.Error(),
		AttemptedAt:   time.Now(),
	}

	if dbErr := m.repo.RecordDelivery(ctx, deliveryAttempt); dbErr != nil {
		logger.Warn("failed to record delivery failure", slog.String("error", dbErr.Error()))
	}

	return err
}

