package whatsapp

import (
	"log/slog"
	"time"
)

// ConnectionWebhookPayload is the domain-side view of the connection.* webhook
// payload (EVENT-04, EVENT-10). Mirrors webhook.ConnectionEventData verbatim —
// duplication avoids the whatsapp→webhook import cycle, same pattern as
// BlocklistWebhookPayload / AccountWebhookPayload in handlers_blocklist.go.
//
// Reason is populated for logged_out / connect_failure / stream_error. BanCode
// and BanExpires are populated only when Kind == "temp_banned" (EVENT-10).
type ConnectionWebhookPayload struct {
	SelfJID    string    `json:"self_jid,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
	Kind       string    `json:"kind"`
	Reason     string    `json:"reason,omitempty"`
	BanCode    int       `json:"ban_code,omitempty"`
	BanExpires time.Time `json:"ban_expires,omitempty"`
}

// connectionKindToEventType maps a ConnectionEvent.Kind discriminator to the
// corresponding plain-string EventType emitted on the webhook bus. Kept as a
// table lookup (not a switch in handleConnection) so the one-to-one mapping
// stays easy to audit against webhook/events.go and 05-RESEARCH EVENT-04.
var connectionKindToEventType = map[string]string{
	"connected":               "connection.connected",
	"disconnected":            "connection.disconnected",
	"logged_out":              "connection.logged_out",
	"temp_banned":             "connection.temp_banned",
	"stream_replaced":         "connection.stream_replaced",
	"stream_error":            "connection.stream_error",
	"connect_failure":         "connection.connect_failure",
	"keepalive_timeout":       "connection.keepalive_timeout",
	"keepalive_restored":      "connection.keepalive_restored",
	"client_outdated":         "connection.client_outdated",
	"paired":                  "connection.paired",
	"manual_reconnect_needed": "connection.manual_reconnect_needed",
}

// handleConnection processes a domain ConnectionEvent (EVENT-04). It updates
// the MCP-visible lastConnectionState under connMu (EVENT-10 surface) and
// emits the corresponding connection.* webhook. Unknown Kind values are logged
// and dropped — the set is closed at the adapter boundary (T-05-23 mitigation:
// no consumer input reaches the discriminator).
func (c *Client) handleConnection(e ConnectionEvent) {
	ctx := WithCorrelationID(c.ctx, newCorrelationID())

	FromContext(ctx).Debug("connection event",
		slog.String("kind", e.Kind),
		slog.String("reason", e.Reason),
	)

	// Update MCP-visible state under mutex (T-05-23).
	c.connMu.Lock()
	c.lastConnectionState = e.Kind
	if e.Kind == "temp_banned" {
		c.lastConnectionTempBan.Code = e.BanCode
		c.lastConnectionTempBan.Expires = e.BanExpires
	}
	c.connMu.Unlock()

	eventType, ok := connectionKindToEventType[e.Kind]
	if !ok {
		c.log.Warnf("unknown connection event kind: %s", e.Kind)
		return
	}

	if c.webhookManager == nil {
		return
	}

	payload := ConnectionWebhookPayload{
		SelfJID:    e.SelfJID.String(),
		Timestamp:  e.Timestamp,
		Kind:       e.Kind,
		Reason:     e.Reason,
		BanCode:    e.BanCode,
		BanExpires: e.BanExpires,
	}
	if err := c.webhookManager.EmitEvent(ctx, eventType, payload); err != nil {
		c.log.Errorf("Failed to emit %s webhook: %v", eventType, err)
	}
}
