package whatsapp

import (
	"log/slog"
	"time"
)

// ChatActionWebhookPayload is the domain-side view of the chat.* (app-state)
// webhook event payloads (pinned / unpinned / archived / unarchived / muted /
// unmuted / starred / unstarred / deleted / read_all / unread_all). Its JSON
// tags mirror webhook.ChatActionEventData exactly — this file cannot import
// the webhook package (webhook depends on whatsapp for correlation-id
// plumbing, so the dependency flows one way), so the shape is duplicated and
// covered by the handler unit tests.
type ChatActionWebhookPayload struct {
	ChatJID   string    `json:"chat_jid"`
	Timestamp time.Time `json:"timestamp"`
	Action    string    `json:"action"`
}

// LabelWebhookPayload is the domain-side view of the label.* webhook event
// payloads (associated / disassociated / edited). See ChatActionWebhookPayload
// for the duplication rationale.
type LabelWebhookPayload struct {
	LabelID    string    `json:"label_id"`
	ChatJID    string    `json:"chat_jid,omitempty"`
	MessageID  string    `json:"message_id,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
	Action     string    `json:"action"`
	LabelName  string    `json:"label_name,omitempty"`
	LabelColor string    `json:"label_color,omitempty"`
}

// handleAppState emits one of 11 chat.* webhooks per domain AppStateEvent
// (EVENT-06, D-10). Webhook-only — no storage writes. Actions outside the
// closed 11-member set (e.g. "cleared", "message_deleted_for_me",
// "push_name_changed", "unarchive_setting_changed", "status_muted",
// "status_unmuted") are logged at debug and skipped with no webhook — they
// carry no chat.* mapping in the Phase 5 taxonomy.
func (c *Client) handleAppState(e AppStateEvent) {
	ctx := WithCorrelationID(c.ctx, newCorrelationID())

	var eventType string
	switch e.Action {
	case "pinned":
		eventType = "chat.pinned"
	case "unpinned":
		eventType = "chat.unpinned"
	case "archived":
		eventType = "chat.archived"
	case "unarchived":
		eventType = "chat.unarchived"
	case "muted":
		eventType = "chat.muted"
	case "unmuted":
		eventType = "chat.unmuted"
	case "starred":
		eventType = "chat.starred"
	case "unstarred":
		eventType = "chat.unstarred"
	case "deleted":
		eventType = "chat.deleted"
	case "read_all":
		eventType = "chat.read_all"
	case "unread_all":
		eventType = "chat.unread_all"
	default:
		// No chat.* webhook mapping — log-only (per plan, D-10).
		FromContext(ctx).Debug("app-state event skipped (no webhook mapping)",
			slog.String("action", e.Action),
			slog.String("chat_jid", e.ChatJID.String()),
		)
		return
	}

	FromContext(ctx).Debug("app-state event",
		slog.String("chat_jid", e.ChatJID.String()),
		slog.String("action", e.Action),
	)

	if c.webhookManager == nil {
		return
	}

	payload := ChatActionWebhookPayload{
		ChatJID:   e.ChatJID.String(),
		Timestamp: e.Timestamp,
		Action:    e.Action,
	}
	if err := c.webhookManager.EmitEvent(ctx, eventType, payload); err != nil {
		c.log.Errorf("Failed to emit %s webhook: %v", eventType, err)
	}
}

// handleLabelEvent emits one of three label.* webhooks per domain LabelEvent
// (EVENT-06, label sub-tree). Webhook-only — no storage writes. Unknown
// Action values are dropped with a warn log (the adapter is expected to
// constrain Action to the closed set).
func (c *Client) handleLabelEvent(e LabelEvent) {
	ctx := WithCorrelationID(c.ctx, newCorrelationID())

	var eventType string
	switch e.Action {
	case "chat_labeled", "message_labeled":
		eventType = "label.associated"
	case "chat_unlabeled", "message_unlabeled":
		eventType = "label.disassociated"
	case "edited":
		eventType = "label.edited"
	default:
		c.log.Warnf("handleLabelEvent: unknown action %q", e.Action)
		return
	}

	FromContext(ctx).Debug("label event",
		slog.String("label_id", e.LabelID),
		slog.String("action", e.Action),
	)

	if c.webhookManager == nil {
		return
	}

	payload := LabelWebhookPayload{
		LabelID:    e.LabelID,
		ChatJID:    e.ChatJID.String(),
		MessageID:  e.MessageID,
		Timestamp:  e.Timestamp,
		Action:     e.Action,
		LabelName:  e.LabelName,
		LabelColor: e.LabelColor,
	}
	if err := c.webhookManager.EmitEvent(ctx, eventType, payload); err != nil {
		c.log.Errorf("Failed to emit %s webhook: %v", eventType, err)
	}
}
