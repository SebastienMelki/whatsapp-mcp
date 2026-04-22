package whatsapp

import (
	"log/slog"
	"time"
)

// PresenceWebhookPayload is the domain-side view of the presence.* webhook
// event payload. Its JSON tags mirror webhook.PresenceEventData exactly —
// this file cannot import that package (webhook depends on whatsapp for
// correlation-id plumbing, so the dependency must flow one way), so the
// shape is duplicated and covered by the handler unit tests.
//
// ChatJID is populated only for typing events; online/offline leave it empty
// (omitempty). Media is populated only for typing events and distinguishes
// text composition ("") from voice-note recording ("audio").
type PresenceWebhookPayload struct {
	FromJID   string    `json:"from_jid"`
	ChatJID   string    `json:"chat_jid,omitempty"`
	Timestamp time.Time `json:"timestamp"`
	State     string    `json:"state"`
	Media     string    `json:"media,omitempty"`
	LastSeen  time.Time `json:"last_seen,omitempty"`
}

// handlePresence emits a presence.online or presence.offline webhook based on
// the Unavailable flag. Webhook-only per D-08 — no storage writes. Presence
// events arrive passively; WhatsApp only sends them for JIDs the client has
// explicitly subscribed to via SubscribePresence, so consumers must already
// have opted in upstream (see 05-RESEARCH.md EVENT-02, anti-spam note).
func (c *Client) handlePresence(p PresenceUpdate) {
	ctx := WithCorrelationID(c.ctx, newCorrelationID())

	state := "online"
	eventType := "presence.online"
	if p.Unavailable {
		state = "offline"
		eventType = "presence.offline"
	}

	FromContext(ctx).Debug("presence update",
		slog.String("from_jid", p.FromJID.String()),
		slog.String("state", state),
	)

	if c.webhookManager == nil {
		return
	}

	payload := PresenceWebhookPayload{
		FromJID:   p.FromJID.String(),
		Timestamp: time.Now().UTC(),
		State:     state,
		LastSeen:  p.LastSeen,
	}
	if err := c.webhookManager.EmitEvent(ctx, eventType, payload); err != nil {
		c.log.Errorf("Failed to emit presence webhook (%s): %v", eventType, err)
	}
}

// handleTyping emits a presence.typing webhook for composing/paused state.
// Webhook-only per D-08 — no storage writes. State is carried verbatim from
// the whatsmeow ChatPresence event ("composing" | "paused"); Media is "" or
// "audio" for voice-note recording.
func (c *Client) handleTyping(t TypingUpdate) {
	ctx := WithCorrelationID(c.ctx, newCorrelationID())

	FromContext(ctx).Debug("typing update",
		slog.String("chat_jid", t.ChatJID.String()),
		slog.String("from_jid", t.FromJID.String()),
		slog.String("state", t.State),
		slog.String("media", t.Media),
	)

	if c.webhookManager == nil {
		return
	}

	payload := PresenceWebhookPayload{
		FromJID:   t.FromJID.String(),
		ChatJID:   t.ChatJID.String(),
		Timestamp: time.Now().UTC(),
		State:     t.State,
		Media:     t.Media,
	}
	if err := c.webhookManager.EmitEvent(ctx, "presence.typing", payload); err != nil {
		c.log.Errorf("Failed to emit typing webhook: %v", err)
	}
}
