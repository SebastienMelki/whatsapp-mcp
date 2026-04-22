package whatsapp

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"whatsapp-mcp/storage/messaging"
)

// ReactionWebhookPayload mirrors webhook.ReactionEventData (same JSON tags)
// so the domain side can build the payload without importing the webhook
// package (which itself depends on whatsapp). Duplicated shape is covered
// by handler unit tests.
type ReactionWebhookPayload struct {
	TargetMessageID string    `json:"target_message_id"`
	ChatJID         string    `json:"chat_jid"`
	SenderJID       string    `json:"sender_jid"`
	Emoji           string    `json:"emoji"`
	Timestamp       time.Time `json:"timestamp"`
}

// MessageMutationWebhookPayload mirrors the edit/revoke subset of
// webhook.MessageEventData (JSON tags kept in sync). Used for
// EventMessageEdited and EventMessageRevoked emissions.
type MessageMutationWebhookPayload struct {
	MessageID string     `json:"message_id"`
	ChatJID   string     `json:"chat_jid"`
	SenderJID string     `json:"sender_jid"`
	Text      string     `json:"text,omitempty"`
	Timestamp time.Time  `json:"timestamp"`
	EditedAt  *time.Time `json:"edited_at,omitempty"`
}

// handleMessage processes a live IncomingMessage translated by the adapter.
// The adapter already skipped SenderKeyDistributionMessage (Pitfall 5) and
// populated msg.Text (including the [Image]/[Video]/... label fallback via
// messageLabel). msg.Media is non-nil when the message carries downloadable media.
func (c *Client) handleMessage(msg IncomingMessage) {
	// Mint a correlation id at event ingress (D-5) and attach it to the
	// lifecycle ctx so every downstream webhook delivery log line carries
	// the same correlation_id attribute.
	ctx := WithCorrelationID(c.ctx, newCorrelationID())

	c.log.Debugf("Received message: %s from %s in %s",
		msg.ID, msg.SenderJID, msg.ChatJID)

	// Media metadata derived from the domain MediaRef.
	var mediaMetadata *messaging.MediaMetadata
	if msg.Media != nil {
		mediaMetadata = c.mediaMetadataFromRef(*msg.Media, false)
	}

	data := messageData{
		MessageID:           msg.ID,
		ChatJID:             msg.ChatJID,
		SenderJID:           msg.SenderJID,
		Text:                msg.Text,
		Timestamp:           msg.Timestamp,
		IsFromMe:            msg.IsFromMe,
		MessageType:         msg.MessageType,
		PushName:            msg.PushName,
		IsGroup:             msg.IsGroup,
		QuotedMessageID:     msg.QuotedMessageID,
		IsViewOnce:          msg.IsViewOnce,
		IsEphemeral:         msg.IsEphemeral,
		EphemeralExpiration: msg.EphemeralExpiration,
	}

	// skip saving poll-related messages
	if data.MessageType == "poll" {
		c.log.Debugf("Skipping poll message (not implemented)")
		return
	}

	if err := c.processMessageData(ctx, data); err != nil {
		return
	}

	// MSG-13 fast-path drain: now that msg.ID is in the messages table, apply
	// any edit/revoke/reaction that arrived before it. Errors are logged inside
	// the drain (it's best-effort — failures don't roll back the save).
	c.drainPendingMutationsFor(ctx, msg.ID)

	if mediaMetadata != nil && msg.Media != nil {
		if err := c.msgRepo.SaveMediaMetadata(ctx, *mediaMetadata); err != nil {
			c.log.Errorf("Failed to save media metadata for %s: %v", msg.ID, err)
		} else {
			c.log.Debugf("Saved media metadata for %s: type=%s, size=%d, status=%s",
				msg.ID, mediaMetadata.MimeType, mediaMetadata.FileSize, mediaMetadata.DownloadStatus)

			if mediaMetadata.DownloadStatus == "pending" {
				c.log.Infof("Auto-downloading %s media (%d bytes) from %s",
					msg.Media.MediaType.String(), mediaMetadata.FileSize, msg.ID)

				// download asynchronously; use c.ctx so shutdown cancels in-flight downloads (T-02-05-02)
				ref := *msg.Media
				go func(meta *messaging.MediaMetadata, msgID string, ref MediaRef) {
					downloadCtx, cancel := context.WithTimeout(c.ctx, 60*time.Second)
					defer cancel()

					filePath, err := c.downloadMediaWithRetry(downloadCtx, ref, meta)
					if err != nil {
						c.log.Errorf("Failed to download media %s: %v", msgID, err)
						if errors.Is(err, ErrMediaExpired) {
							if dbErr := c.msgRepo.UpdateDownloadStatus(c.ctx, msgID, "expired", nil, err); dbErr != nil {
								c.log.Warnf("Failed to update download status for %s: %v", msgID, dbErr)
							}
						} else {
							if dbErr := c.msgRepo.UpdateDownloadStatus(c.ctx, msgID, "failed", nil, err); dbErr != nil {
								c.log.Warnf("Failed to update download status for %s: %v", msgID, dbErr)
							}
						}
					} else {
						if dbErr := c.msgRepo.UpdateDownloadStatus(c.ctx, msgID, "downloaded", &filePath, nil); dbErr != nil {
							c.log.Warnf("Failed to update download status for %s: %v", msgID, dbErr)
						}
					}
				}(mediaMetadata, msg.ID, ref)
			} else {
				c.log.Debugf("Skipping auto-download for %s media (%d bytes) from %s (status: %s)",
					msg.Media.MediaType.String(), mediaMetadata.FileSize, msg.ID, mediaMetadata.DownloadStatus)
			}
		}
	}

	// Emit webhook event if manager is configured
	if c.webhookManager != nil {
		chatPushName, chatContactName := c.getChatInfo(ctx, data.ChatJID, data.IsGroup, data.PushName)

		chatName := chatContactName
		if chatName == "" {
			chatName = chatPushName
		}

		var senderPushName, senderContactName string
		if !data.IsFromMe {
			senderPushName, senderContactName = c.getChatInfo(ctx, data.SenderJID, false, data.PushName)
		}

		msgWithNames := messaging.MessageWithNames{
			Message: messaging.Message{
				ID:                  data.MessageID,
				ChatJID:             c.normalizeJID(ctx, data.ChatJID).String(),
				SenderJID:           c.normalizeJID(ctx, data.SenderJID).String(),
				Text:                data.Text,
				Timestamp:           data.Timestamp,
				IsFromMe:            data.IsFromMe,
				MessageType:         data.MessageType,
				QuotedMessageID:     data.QuotedMessageID,
				IsViewOnce:          data.IsViewOnce,
				IsEphemeral:         data.IsEphemeral,
				EphemeralExpiration: data.EphemeralExpiration,
			},
			ChatName:          chatName,
			SenderPushName:    senderPushName,
			SenderContactName: senderContactName,
			MediaMetadata:     mediaMetadata,
		}

		if err := c.webhookManager.EmitMessageEvent(msgWithNames); err != nil {
			c.log.Errorf("Failed to emit webhook event: %v", err)
		}
	}
}

// -----------------------------------------------------------------------------
// MSG-01 / MSG-02 / MSG-03 handlers
// -----------------------------------------------------------------------------

// handleReaction processes a ReactionEvent. If the target message is not yet
// in the DB, the reaction is stashed in pending_mutations and drained on the
// next SaveMessage for that ID (or on history-sync backstop). Empty emoji =
// un-react (applyReaction DELETEs the row).
func (c *Client) handleReaction(r ReactionEvent) {
	ctx := WithCorrelationID(c.ctx, newCorrelationID())
	targetID := c.normalizeJID(ctx, r.ChatJID).String()
	senderJID := c.normalizeJID(ctx, r.SenderJID).String()

	target, err := c.msgRepo.GetMessageByID(ctx, r.TargetID)
	if err != nil {
		c.log.Errorf("handleReaction: lookup target %s: %v", r.TargetID, err)
		return
	}
	if target == nil {
		c.stashPendingMutation(ctx, messaging.PendingMutation{
			MutationType:    "reaction",
			TargetMessageID: r.TargetID,
			ChatJID:         targetID,
			SenderJID:       senderJID,
			ReceivedAt:      r.Timestamp,
			ExpiresAt:       r.Timestamp.Add(c.pendingMutationsTTL),
		}, r)
		return
	}
	c.applyReaction(ctx, r)
}

// applyReaction persists (or un-persists) a reaction and emits the webhook.
func (c *Client) applyReaction(ctx context.Context, r ReactionEvent) {
	chatJID := c.normalizeJID(ctx, r.ChatJID).String()
	senderJID := c.normalizeJID(ctx, r.SenderJID).String()
	if r.Emoji == "" {
		if err := c.msgRepo.DeleteReaction(ctx, r.TargetID, senderJID); err != nil {
			c.log.Errorf("applyReaction: delete %s from %s: %v", r.TargetID, senderJID, err)
		}
	} else {
		if err := c.msgRepo.SaveReaction(ctx, messaging.Reaction{
			TargetMessageID: r.TargetID,
			ChatJID:         chatJID,
			SenderJID:       senderJID,
			Emoji:           r.Emoji,
			Timestamp:       r.Timestamp,
		}); err != nil {
			c.log.Errorf("applyReaction: save reaction for %s: %v", r.TargetID, err)
		}
	}

	if c.webhookManager == nil {
		return
	}
	payload := ReactionWebhookPayload{
		TargetMessageID: r.TargetID,
		ChatJID:         chatJID,
		SenderJID:       senderJID,
		Emoji:           r.Emoji,
		Timestamp:       r.Timestamp,
	}
	if err := c.webhookManager.EmitEvent(ctx, "message.reacted", payload); err != nil {
		c.log.Errorf("applyReaction: emit webhook: %v", err)
	}
}

// handleMessageEdit processes a MessageEdit. Orphan → pending_mutations.
func (c *Client) handleMessageEdit(e MessageEdit) {
	ctx := WithCorrelationID(c.ctx, newCorrelationID())
	chatJID := c.normalizeJID(ctx, e.ChatJID).String()
	senderJID := c.normalizeJID(ctx, e.SenderJID).String()

	target, err := c.msgRepo.GetMessageByID(ctx, e.TargetID)
	if err != nil {
		c.log.Errorf("handleMessageEdit: lookup target %s: %v", e.TargetID, err)
		return
	}
	if target == nil {
		c.stashPendingMutation(ctx, messaging.PendingMutation{
			MutationType:    "edit",
			TargetMessageID: e.TargetID,
			ChatJID:         chatJID,
			SenderJID:       senderJID,
			ReceivedAt:      e.EditedAt,
			ExpiresAt:       e.EditedAt.Add(c.pendingMutationsTTL),
		}, e)
		return
	}
	c.applyEdit(ctx, e, target)
}

// applyEdit updates messages.text, appends to edit_history, and emits the
// message.edited webhook carrying the new content.
//
// T-05-24 mitigation: the caller must pass the already-fetched target
// Message. applyEdit compares target.SenderJID to the normalized edit
// sender and aborts on mismatch — an attacker who fabricates an edit
// ProtocolMessage against a target id they do not own cannot mutate
// someone else's text here or via the drain path.
func (c *Client) applyEdit(ctx context.Context, e MessageEdit, target *messaging.Message) {
	if target == nil {
		c.log.Errorf("applyEdit: nil target for %s", e.TargetID)
		return
	}
	editSender := c.normalizeJID(ctx, e.SenderJID).String()
	if target.SenderJID != editSender {
		c.log.Warnf("applyEdit: sender mismatch on %s (target sender=%s, edit sender=%s) — ignoring",
			e.TargetID, target.SenderJID, editSender)
		return
	}
	oldContent := target.Text
	if err := c.msgRepo.UpdateMessageText(ctx, e.TargetID, e.NewContent); err != nil {
		c.log.Errorf("applyEdit: update text for %s: %v", e.TargetID, err)
	}
	if err := c.msgRepo.SaveEditHistory(ctx, messaging.EditHistoryEntry{
		MessageID:  e.TargetID,
		EditedAt:   e.EditedAt,
		OldContent: oldContent,
		NewContent: e.NewContent,
	}); err != nil {
		c.log.Errorf("applyEdit: save edit_history for %s: %v", e.TargetID, err)
	}

	if c.webhookManager == nil {
		return
	}
	editedAt := e.EditedAt
	payload := MessageMutationWebhookPayload{
		MessageID: e.TargetID,
		ChatJID:   c.normalizeJID(ctx, e.ChatJID).String(),
		SenderJID: c.normalizeJID(ctx, e.SenderJID).String(),
		Text:      e.NewContent,
		Timestamp: e.EditedAt,
		EditedAt:  &editedAt,
	}
	if err := c.webhookManager.EmitEvent(ctx, "message.edited", payload); err != nil {
		c.log.Errorf("applyEdit: emit webhook: %v", err)
	}
}

// handleMessageRevoke processes a MessageRevoke. Orphan → pending_mutations.
func (c *Client) handleMessageRevoke(r MessageRevoke) {
	ctx := WithCorrelationID(c.ctx, newCorrelationID())
	chatJID := c.normalizeJID(ctx, r.ChatJID).String()
	senderJID := c.normalizeJID(ctx, r.SenderJID).String()

	target, err := c.msgRepo.GetMessageByID(ctx, r.TargetID)
	if err != nil {
		c.log.Errorf("handleMessageRevoke: lookup target %s: %v", r.TargetID, err)
		return
	}
	if target == nil {
		c.stashPendingMutation(ctx, messaging.PendingMutation{
			MutationType:    "revoke",
			TargetMessageID: r.TargetID,
			ChatJID:         chatJID,
			SenderJID:       senderJID,
			ReceivedAt:      r.RevokedAt,
			ExpiresAt:       r.RevokedAt.Add(c.pendingMutationsTTL),
		}, r)
		return
	}
	c.applyRevoke(ctx, r)
}

// applyRevoke marks the target message deleted and emits the webhook.
func (c *Client) applyRevoke(ctx context.Context, r MessageRevoke) {
	if err := c.msgRepo.MarkMessageDeleted(ctx, r.TargetID, r.RevokedAt); err != nil {
		c.log.Errorf("applyRevoke: mark deleted for %s: %v", r.TargetID, err)
	}
	if c.webhookManager == nil {
		return
	}
	payload := MessageMutationWebhookPayload{
		MessageID: r.TargetID,
		ChatJID:   c.normalizeJID(ctx, r.ChatJID).String(),
		SenderJID: c.normalizeJID(ctx, r.SenderJID).String(),
		Timestamp: r.RevokedAt,
	}
	if err := c.webhookManager.EmitEvent(ctx, "message.revoked", payload); err != nil {
		c.log.Errorf("applyRevoke: emit webhook: %v", err)
	}
}

// stashPendingMutation JSON-marshals payload into pm.Payload and writes pm to
// the pending_mutations table. Centralised here so all three handlers share
// one marshaling error path.
func (c *Client) stashPendingMutation(ctx context.Context, pm messaging.PendingMutation, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		c.log.Errorf("stashPendingMutation: marshal %s payload: %v", pm.MutationType, err)
		return
	}
	pm.Payload = string(data)
	if err := c.msgRepo.SavePendingMutation(ctx, pm); err != nil {
		c.log.Errorf("stashPendingMutation: save %s for %s: %v", pm.MutationType, pm.TargetMessageID, err)
	}
}

// drainPendingMutationsFor applies every pending mutation row whose
// target_message_id matches messageID, in insertion order. Called after
// every successful SaveMessage (fast-path, D-02). Unknown mutation_type
// entries are logged and skipped; all rows are deleted after application
// regardless of apply success so a poison row can't block subsequent
// saves.
func (c *Client) drainPendingMutationsFor(ctx context.Context, messageID string) {
	pending, err := c.msgRepo.DrainPendingMutationsForTarget(ctx, messageID)
	if err != nil {
		c.log.Errorf("drainPendingMutationsFor(%s): %v", messageID, err)
		return
	}
	for _, p := range pending {
		switch p.MutationType {
		case "reaction":
			var r ReactionEvent
			if err := json.Unmarshal([]byte(p.Payload), &r); err != nil {
				c.log.Errorf("drain: unmarshal reaction %d: %v", p.ID, err)
			} else {
				c.applyReaction(ctx, r)
			}
		case "edit":
			var e MessageEdit
			if err := json.Unmarshal([]byte(p.Payload), &e); err != nil {
				c.log.Errorf("drain: unmarshal edit %d: %v", p.ID, err)
			} else {
				cur, err := c.msgRepo.GetMessageByID(ctx, p.TargetMessageID)
				if err != nil || cur == nil {
					c.log.Warnf("drain: edit %d target lookup failed: err=%v nil=%v", p.ID, err, cur == nil)
				} else {
					c.applyEdit(ctx, e, cur)
				}
			}
		case "revoke":
			var rv MessageRevoke
			if err := json.Unmarshal([]byte(p.Payload), &rv); err != nil {
				c.log.Errorf("drain: unmarshal revoke %d: %v", p.ID, err)
			} else {
				c.applyRevoke(ctx, rv)
			}
		default:
			c.log.Warnf("drain: unknown mutation_type %q on row %d", p.MutationType, p.ID)
		}
		if err := c.msgRepo.DeletePendingMutation(ctx, p.ID); err != nil {
			c.log.Errorf("drain: delete pending mutation %d: %v", p.ID, err)
		}
	}
}

// drainAllApplicablePendingMutations scans pending_mutations and applies any
// rows whose target_message_id is now in messages. Called by
// handleHistorySync after a batch completes (D-02 backstop). The per-target
// work is delegated to drainPendingMutationsFor so the switch/apply logic
// has a single home.
func (c *Client) drainAllApplicablePendingMutations(ctx context.Context) {
	pending, err := c.msgRepo.ListAllPendingMutations(ctx)
	if err != nil {
		c.log.Errorf("drainAllApplicablePendingMutations: list: %v", err)
		return
	}
	seen := make(map[string]struct{}, len(pending))
	for _, p := range pending {
		if _, done := seen[p.TargetMessageID]; done {
			continue
		}
		target, err := c.msgRepo.GetMessageByID(ctx, p.TargetMessageID)
		if err != nil {
			c.log.Debugf("drainAll: lookup %s: %v", p.TargetMessageID, err)
			continue
		}
		if target == nil {
			continue
		}
		seen[p.TargetMessageID] = struct{}{}
		c.drainPendingMutationsFor(ctx, p.TargetMessageID)
	}
}
