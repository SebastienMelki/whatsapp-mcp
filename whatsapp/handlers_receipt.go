package whatsapp

import (
	"log/slog"
	"time"

	"whatsapp-mcp/storage/messaging"
)

// ReceiptWebhookPayload is the domain-side view of the receipt.* webhook
// event payload. Its JSON tags mirror webhook.ReceiptEventData exactly —
// this file cannot import that package (webhook depends on whatsapp for
// correlation-id plumbing, so the dependency must flow one way), so the
// shape is duplicated and covered by the handler unit tests.
type ReceiptWebhookPayload struct {
	ChatJID    string    `json:"chat_jid"`
	SenderJID  string    `json:"sender_jid"`
	MessageIDs []string  `json:"message_ids"`
	Timestamp  time.Time `json:"timestamp"`
	Type       string    `json:"type"`
}

// handleReceipt persists each incoming receipt as one row per
// (message_id, recipient_jid, receipt_type) and emits a single
// receipt.delivered / receipt.read / receipt.played webhook carrying all
// MessageIDs in the batch. read-self and any other non-catalog types are
// persisted (so downstream inspection can see the full timeline) but
// deliberately skip the webhook: read-self is noise for consumers that
// already know the user's own reads (D-08 pattern — log-only).
func (c *Client) handleReceipt(r ReceiptUpdate) {
	ctx := WithCorrelationID(c.ctx, newCorrelationID())
	chatJID := c.normalizeJID(ctx, r.ChatJID).String()
	senderJID := c.normalizeJID(ctx, r.SenderJID).String()

	for _, msgID := range r.MessageIDs {
		rec := messaging.Receipt{
			MessageID:    msgID,
			ChatJID:      chatJID,
			RecipientJID: senderJID,
			ReceiptType:  r.Type,
			ReceivedAt:   r.Timestamp,
		}
		if err := c.msgRepo.SaveReceipt(ctx, rec); err != nil {
			c.log.Errorf("Failed to save receipt for message %s: %v", msgID, err)
		}
	}

	var eventType string
	switch r.Type {
	case "delivered":
		eventType = "receipt.delivered"
	case "read":
		eventType = "receipt.read"
	case "played":
		eventType = "receipt.played"
	default:
		FromContext(ctx).Debug("receipt persisted without webhook emit",
			slog.String("type", r.Type),
			slog.String("sender_jid", senderJID),
			slog.Int("message_count", len(r.MessageIDs)),
		)
		return
	}

	if c.webhookManager == nil {
		return
	}

	payload := ReceiptWebhookPayload{
		ChatJID:    chatJID,
		SenderJID:  senderJID,
		MessageIDs: r.MessageIDs,
		Timestamp:  r.Timestamp,
		Type:       r.Type,
	}
	if err := c.webhookManager.EmitEvent(ctx, eventType, payload); err != nil {
		c.log.Errorf("Failed to emit receipt webhook (%s): %v", eventType, err)
	}
}
