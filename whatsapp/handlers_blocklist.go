package whatsapp

import (
	"log/slog"
	"time"
)

// BlocklistChangeWebhookPayload is the domain-side view of one per-JID
// blocklist transition. Mirrors webhook.BlocklistChange verbatim — duplication
// avoids the whatsapp→webhook import cycle, same pattern as
// ChatActionWebhookPayload in handlers_appstate.go.
type BlocklistChangeWebhookPayload struct {
	JID    string `json:"jid"`
	Action string `json:"action"`
}

// BlocklistWebhookPayload is the domain-side view of the blocklist.updated
// webhook payload. Mirrors webhook.AccountEventData (EventKind="blocklist_updated",
// BlocklistChanges populated).
type BlocklistWebhookPayload struct {
	Timestamp        time.Time                       `json:"timestamp"`
	EventKind        string                          `json:"event_kind"`
	BlocklistChanges []BlocklistChangeWebhookPayload `json:"blocklist_changes,omitempty"`
}

// AccountWebhookPayload is the domain-side view of the account.* webhook
// payloads (identity_changed, privacy_updated). Mirrors webhook.AccountEventData.
// See BlocklistWebhookPayload for the duplication rationale.
type AccountWebhookPayload struct {
	JID       string            `json:"jid,omitempty"`
	Timestamp time.Time         `json:"timestamp"`
	EventKind string            `json:"event_kind"`
	Implicit  bool              `json:"implicit,omitempty"`
	Changed   map[string]string `json:"changed,omitempty"`
}

// NewsletterWebhookPayload is the domain-side view of the newsletter.received
// webhook payload (EVENT-09, D-09 stub-and-route). Mirrors
// webhook.NewsletterEventData.
type NewsletterWebhookPayload struct {
	NewsletterJID string    `json:"newsletter_jid"`
	Timestamp     time.Time `json:"timestamp"`
	EventKind     string    `json:"event_kind"`
}

// handleBlocklist emits the blocklist.updated webhook for a domain
// BlocklistUpdate (EVENT-07). Webhook-only — no storage writes. The payload
// carries the full list of per-JID block/unblock transitions verbatim.
func (c *Client) handleBlocklist(b BlocklistUpdate) {
	ctx := WithCorrelationID(c.ctx, newCorrelationID())

	FromContext(ctx).Debug("blocklist updated",
		slog.Int("changes", len(b.Changes)),
	)

	if c.webhookManager == nil {
		return
	}

	changes := make([]BlocklistChangeWebhookPayload, len(b.Changes))
	for i, ch := range b.Changes {
		changes[i] = BlocklistChangeWebhookPayload{
			JID:    ch.JID.String(),
			Action: ch.Action,
		}
	}
	payload := BlocklistWebhookPayload{
		Timestamp:        b.Timestamp,
		EventKind:        "blocklist_updated",
		BlocklistChanges: changes,
	}
	if err := c.webhookManager.EmitEvent(ctx, "blocklist.updated", payload); err != nil {
		c.log.Errorf("Failed to emit blocklist.updated webhook: %v", err)
	}
}

// handleIdentity emits the account.identity_changed webhook for a domain
// IdentityChange (EVENT-08). Webhook-only — no storage writes. Per T-05-18 the
// payload carries only JID + implicit flag; no identity key material is exposed.
func (c *Client) handleIdentity(i IdentityChange) {
	ctx := WithCorrelationID(c.ctx, newCorrelationID())

	FromContext(ctx).Info("identity changed",
		slog.String("jid", i.JID.String()),
		slog.Bool("implicit", i.Implicit),
	)

	if c.webhookManager == nil {
		return
	}

	payload := AccountWebhookPayload{
		JID:       i.JID.String(),
		Timestamp: i.Timestamp,
		EventKind: "identity_changed",
		Implicit:  i.Implicit,
	}
	if err := c.webhookManager.EmitEvent(ctx, "account.identity_changed", payload); err != nil {
		c.log.Errorf("Failed to emit account.identity_changed webhook: %v", err)
	}
}

// handlePrivacy emits the account.privacy_updated webhook for a domain
// PrivacySettingsChange (EVENT-08). Webhook-only — no storage writes.
func (c *Client) handlePrivacy(p PrivacySettingsChange) {
	ctx := WithCorrelationID(c.ctx, newCorrelationID())

	FromContext(ctx).Debug("privacy settings updated",
		slog.Int("changed", len(p.Changed)),
	)

	if c.webhookManager == nil {
		return
	}

	payload := AccountWebhookPayload{
		Timestamp: p.Timestamp,
		EventKind: "privacy_updated",
		Changed:   p.Changed,
	}
	if err := c.webhookManager.EmitEvent(ctx, "account.privacy_updated", payload); err != nil {
		c.log.Errorf("Failed to emit account.privacy_updated webhook: %v", err)
	}
}

// handleNewsletter emits the newsletter.received webhook for a domain
// NewsletterEvent (EVENT-09, D-09 stub-and-route). All four whatsmeow
// newsletter sub-events (join / leave / mute_change / live_update) route
// through this single handler; the EventKind discriminator is set at the
// adapter boundary and passed through verbatim. T-05-20: the set of kinds
// is closed at the adapter; consumers see no unvetted input.
func (c *Client) handleNewsletter(n NewsletterEvent) {
	ctx := WithCorrelationID(c.ctx, newCorrelationID())

	FromContext(ctx).Debug("newsletter event",
		slog.String("newsletter_jid", n.NewsletterJID.String()),
		slog.String("event_kind", n.EventKind),
	)

	if c.webhookManager == nil {
		return
	}

	payload := NewsletterWebhookPayload{
		NewsletterJID: n.NewsletterJID.String(),
		Timestamp:     n.Timestamp,
		EventKind:     n.EventKind,
	}
	if err := c.webhookManager.EmitEvent(ctx, "newsletter.received", payload); err != nil {
		c.log.Errorf("Failed to emit newsletter.received webhook: %v", err)
	}
}
