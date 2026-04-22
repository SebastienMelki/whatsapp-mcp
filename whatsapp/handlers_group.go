package whatsapp

import (
	"log/slog"
	"time"

	"whatsapp-mcp/storage/messaging"
)

// GroupMemberWebhookPayload is the domain-side view of the
// group.member_added / group.member_removed / group.promoted / group.demoted /
// group.joined / group.left webhook event payloads. Its JSON tags mirror
// webhook.GroupMemberEventData exactly — this file cannot import that package
// (webhook depends on whatsapp for correlation-id plumbing, so the dependency
// flows one way), so the shape is duplicated and covered by the handler unit
// tests.
type GroupMemberWebhookPayload struct {
	GroupJID  string    `json:"group_jid"`
	ActorJID  string    `json:"actor_jid,omitempty"`
	Timestamp time.Time `json:"timestamp"`
	Members   []string  `json:"members"`
}

// GroupMetaWebhookPayload is the domain-side view of the
// group.subject_changed / group.description_changed / group.picture_changed /
// group.announce_changed / group.locked / group.unlocked webhook event
// payloads. See GroupMemberWebhookPayload for the duplication rationale.
type GroupMetaWebhookPayload struct {
	GroupJID   string    `json:"group_jid"`
	ActorJID   string    `json:"actor_jid,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
	ChangeType string    `json:"change_type"`
	NewValue   string    `json:"new_value,omitempty"`
}

// handleGroupInfo processes group info updates like name changes.
func (c *Client) handleGroupInfo(chg GroupInfoChange) {
	if chg.Name == "" {
		return
	}

	// Mint a correlation id at event ingress (D-5).
	ctx := WithCorrelationID(c.ctx, newCorrelationID())
	groupJID := c.normalizeJID(ctx, chg.JID).String()

	chat := messaging.Chat{
		JID:             groupJID,
		PushName:        chg.Name, // group name goes in PushName
		LastMessageTime: chg.Timestamp,
		IsGroup:         true,
	}

	if err := c.msgRepo.SaveChat(ctx, chat); err != nil {
		c.log.Errorf("Failed to update group name: %v", err)
		return
	}

	c.log.Infof("Updated group name: %s -> %s", chg.JID, chg.Name)
}

// handleGroupMemberEvent emits one of six group.* membership webhooks
// (added / removed / promoted / demoted / joined / left) per domain
// GroupMemberEvent. Webhook-only — no storage writes; group metadata is
// rediscovered lazily on demand. Unknown Action values are dropped with a
// warn log (the adapter is expected to constrain Action to the closed set).
func (c *Client) handleGroupMemberEvent(e GroupMemberEvent) {
	ctx := WithCorrelationID(c.ctx, newCorrelationID())

	var eventType string
	switch e.Action {
	case "added":
		eventType = "group.member_added"
	case "removed":
		eventType = "group.member_removed"
	case "promoted":
		eventType = "group.promoted"
	case "demoted":
		eventType = "group.demoted"
	case "joined":
		eventType = "group.joined"
	case "left":
		eventType = "group.left"
	default:
		c.log.Warnf("handleGroupMemberEvent: unknown action %q", e.Action)
		return
	}

	FromContext(ctx).Debug("group member event",
		slog.String("group_jid", e.GroupJID.String()),
		slog.String("action", e.Action),
		slog.Int("member_count", len(e.Members)),
	)

	if c.webhookManager == nil {
		return
	}

	members := make([]string, len(e.Members))
	for i, m := range e.Members {
		members[i] = m.String()
	}
	payload := GroupMemberWebhookPayload{
		GroupJID:  e.GroupJID.String(),
		ActorJID:  e.ActorJID.String(),
		Timestamp: e.Timestamp,
		Members:   members,
	}
	if err := c.webhookManager.EmitEvent(ctx, eventType, payload); err != nil {
		c.log.Errorf("Failed to emit %s webhook: %v", eventType, err)
	}
}

// handleGroupMetaEvent emits one of six group.* metadata webhooks
// (subject_changed / description_changed / picture_changed / announce_changed
// / locked / unlocked) per domain GroupMetaEvent. Webhook-only — no storage
// writes.
//
// NOTE: ChangeType="ephemeral" is intentionally dropped with a warn log —
// there is no EventGroupEphemeralChanged in the webhook taxonomy (plan 05-04
// explicitly left this as skip-with-warn to avoid adding a 60th EventType
// constant in this plan).
func (c *Client) handleGroupMetaEvent(e GroupMetaEvent) {
	ctx := WithCorrelationID(c.ctx, newCorrelationID())

	var eventType string
	switch e.ChangeType {
	case "name":
		eventType = "group.subject_changed"
	case "description":
		eventType = "group.description_changed"
	case "announce":
		eventType = "group.announce_changed"
	case "picture":
		eventType = "group.picture_changed"
	case "locked":
		if e.NewValue == "true" {
			eventType = "group.locked"
		} else {
			eventType = "group.unlocked"
		}
	case "ephemeral":
		c.log.Warnf("handleGroupMetaEvent: ephemeral change_type has no webhook mapping (skipped)")
		return
	default:
		c.log.Warnf("handleGroupMetaEvent: unknown change_type %q", e.ChangeType)
		return
	}

	FromContext(ctx).Debug("group meta event",
		slog.String("group_jid", e.GroupJID.String()),
		slog.String("change_type", e.ChangeType),
		slog.String("new_value", e.NewValue),
	)

	if c.webhookManager == nil {
		return
	}

	payload := GroupMetaWebhookPayload{
		GroupJID:   e.GroupJID.String(),
		ActorJID:   e.ActorJID.String(),
		Timestamp:  e.Timestamp,
		ChangeType: e.ChangeType,
		NewValue:   e.NewValue,
	}
	if err := c.webhookManager.EmitEvent(ctx, eventType, payload); err != nil {
		c.log.Errorf("Failed to emit %s webhook: %v", eventType, err)
	}
}
