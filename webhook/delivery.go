package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"whatsapp-mcp/storage/webhooks"
)

// deliverWebhook sends a webhook payload via HTTP POST with retry logic.
func (m *WebhookManager) deliverWebhook(webhook webhooks.Registration, payload WebhookPayload, attempt int) error {
	m.log.Printf("Delivering webhook: webhook_id=%s payload_id=%s attempt=%d url=%s",
		webhook.ID, payload.ID, attempt, redactURL(webhook.URL))

	// Serialize payload to JSON
	jsonData, err := json.Marshal(payload)
	if err != nil {
		return m.recordFailure(m.ctx, webhook, payload, attempt, 0, fmt.Errorf("failed to marshal payload: %w", err))
	}

	// Create HTTP request bound to the manager context so Stop() can cancel
	// in-flight POSTs (D-16) instead of waiting for httpClient.Timeout.
	req, err := http.NewRequestWithContext(m.ctx, http.MethodPost, webhook.URL, bytes.NewBuffer(jsonData))
	if err != nil {
		return m.recordFailure(m.ctx, webhook, payload, attempt, 0, fmt.Errorf("failed to create request: %w", err))
	}

	// Set headers
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "WhatsApp-MCP-Webhook/1.0")
	req.Header.Set("X-Webhook-ID", webhook.ID)
	req.Header.Set("X-Event-ID", payload.ID)

	// Calculate HMAC signature if secret is configured
	if webhook.Secret != "" {
		signature := calculateSignature(jsonData, webhook.Secret)
		req.Header.Set("X-Webhook-Signature", signature)
	}

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return m.recordFailure(m.ctx, webhook, payload, attempt, 0, fmt.Errorf("request failed: %w", err))
	}
	defer resp.Body.Close()

	// Check status code
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Read response body only for error reporting (with 1MB limit to prevent memory exhaustion)
		limitedReader := io.LimitReader(resp.Body, 1024*1024)
		body, _ := io.ReadAll(limitedReader)
		return m.recordFailure(m.ctx, webhook, payload, attempt, resp.StatusCode,
			fmt.Errorf("unexpected status code %d: %s", resp.StatusCode, string(body)))
	}

	// Success!
	m.log.Printf("Webhook delivered successfully: webhook_id=%s payload_id=%s status=%d",
		webhook.ID, payload.ID, resp.StatusCode)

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

	if err := m.repo.RecordDelivery(m.ctx, deliveryAttempt); err != nil {
		m.log.Printf("Warning: Failed to record successful delivery: %v", err)
	}

	return nil
}

// recordFailure logs a failed delivery attempt.
func (m *WebhookManager) recordFailure(ctx context.Context, webhook webhooks.Registration, payload WebhookPayload, attempt int, statusCode int, err error) error {
	m.log.Printf("Webhook delivery failed: webhook_id=%s payload_id=%s attempt=%d error=%v",
		webhook.ID, payload.ID, attempt, err)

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
		m.log.Printf("Warning: Failed to record delivery failure: %v", dbErr)
	}

	return err
}

// calculateSignature computes HMAC-SHA256 signature for webhook authenticity.
func calculateSignature(payload []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}
