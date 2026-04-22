package whatsapp

import (
	"log/slog"
	"time"

	"whatsapp-mcp/storage/messaging"
)

// CallWebhookPayload is the domain-side view of the call.* webhook event
// payload. JSON tags mirror webhook.CallEventData exactly — this file cannot
// import that package (webhook depends on whatsapp for correlation-id
// plumbing, so the dependency flows one way), so the shape is duplicated and
// covered by the handler unit tests.
type CallWebhookPayload struct {
	CallID    string    `json:"call_id"`
	ChatJID   string    `json:"chat_jid"`
	CallerJID string    `json:"caller_jid"`
	Timestamp time.Time `json:"timestamp"`
	Type      string    `json:"type"`
	Reason    string    `json:"reason,omitempty"`
}

// handleCall persists the call event to call_log (UPSERT on call_id so
// state transitions offer -> accept -> terminate reuse the row) and emits
// the matching call.* webhook. Unknown Type values are dropped with a debug
// log (the adapter already constrains Type to the closed catalog).
func (c *Client) handleCall(e CallEvent) {
	ctx := WithCorrelationID(c.ctx, newCorrelationID())
	chatJID := c.normalizeJID(ctx, e.ChatJID).String()
	callerJID := c.normalizeJID(ctx, e.CallerJID).String()

	entry := messaging.CallLogEntry{
		CallID:    e.CallID,
		ChatJID:   chatJID,
		CallerJID: callerJID,
		EventType: e.Type,
		Reason:    e.Reason,
		Timestamp: e.Timestamp,
	}
	if err := c.msgRepo.SaveCallEvent(ctx, entry); err != nil {
		c.log.Errorf("Failed to save call event %s: %v", e.CallID, err)
	}

	var eventType string
	switch e.Type {
	case "offer":
		eventType = "call.offer"
	case "accept":
		eventType = "call.accept"
	case "terminate":
		eventType = "call.terminate"
	case "reject":
		eventType = "call.reject"
	case "offer_notice":
		eventType = "call.offer_notice"
	case "relay_latency":
		eventType = "call.relay_latency"
	default:
		FromContext(ctx).Debug("call event with unknown type",
			slog.String("call_id", e.CallID),
			slog.String("type", e.Type),
		)
		return
	}

	FromContext(ctx).Debug("call event",
		slog.String("call_id", e.CallID),
		slog.String("chat_jid", chatJID),
		slog.String("type", e.Type),
	)

	if c.webhookManager == nil {
		return
	}

	payload := CallWebhookPayload{
		CallID:    e.CallID,
		ChatJID:   chatJID,
		CallerJID: callerJID,
		Timestamp: e.Timestamp,
		Type:      e.Type,
		Reason:    e.Reason,
	}
	if err := c.webhookManager.EmitEvent(ctx, eventType, payload); err != nil {
		c.log.Errorf("Failed to emit %s webhook: %v", eventType, err)
	}
}
