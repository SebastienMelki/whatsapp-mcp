package whatsapp

import "log/slog"

// handleContact processes contact info updates from app state sync.
func (c *Client) handleContact(upd ContactUpdate) {
	// Mint a correlation id at event ingress (D-5). Even for bookkeeping-only
	// handlers this gives the debug line a traceable identifier.
	ctx := WithCorrelationID(c.ctx, newCorrelationID())
	FromContext(ctx).Debug("contact info updated",
		slog.String("jid", upd.JID.String()),
		slog.String("full_name", upd.FullName),
		slog.String("first_name", upd.FirstName),
	)
	// contact info is stored in the adapter's contact cache — no additional
	// action needed here; getChatInfo() will retrieve it via LookupContact.
}

// handlePushName processes push name updates from WhatsApp.
func (c *Client) handlePushName(upd PushNameUpdate) {
	// Mint a correlation id at event ingress (D-5).
	ctx := WithCorrelationID(c.ctx, newCorrelationID())
	FromContext(ctx).Debug("push name updated",
		slog.String("jid", upd.JID.String()),
		slog.String("new_push_name", upd.NewPushName),
	)
	// push name is stored in the adapter's contact cache — no additional
	// action needed here; getChatInfo() will retrieve it via LookupContact.
}
