package whatsapp

import (
	"context"
	"time"

	"whatsapp-mcp/storage/messaging"
)

// normalizeJID converts a domain JID to canonical form:
//   - LID JIDs are resolved to their PN counterpart via the adapter
//     (falling through unchanged when the resolver fails).
//   - Other server types (g.us, broadcast, newsletter) are returned as-is.
//   - User JIDs have their device suffix stripped via WithoutDevice.
func (c *Client) normalizeJID(ctx context.Context, jid JID) JID {
	if jid.IsEmpty() {
		return jid
	}

	// groups, broadcasts, and newsletters don't have PN/LID variations
	switch jid.Server() {
	case "g.us", "broadcast", "newsletter":
		return jid
	}

	// LID → PN conversion
	if jid.IsLID() {
		pn, err := c.wa.ResolveLIDtoPN(ctx, jid)
		if err == nil && !pn.IsEmpty() {
			jid = pn
		}
		// fall through to use LID on error
	}

	return jid.WithoutDevice()
}

// messageData holds parsed message information for processing.
// Kept to minimize diff size in processMessageData; all fields are domain-typed.
type messageData struct {
	MessageID   string
	ChatJID     JID
	SenderJID   JID
	Text        string
	Timestamp   time.Time
	IsFromMe    bool
	MessageType string
	PushName    string // sender's WhatsApp display name from message
	IsGroup     bool

	// Phase 5 plan 09 additive fields. Zero-value means "not set" — existing
	// callers that don't populate them get the same persistence shape as
	// Phase 2.
	QuotedMessageID     string
	IsViewOnce          bool
	IsEphemeral         bool
	EphemeralExpiration uint32

	// Phase 5 plan 10 (MSG-08, MSG-09) additive fields.
	VCardContent    string
	LocationLat     float64
	LocationLng     float64
	LocationName    string
	LocationAddress string
}

// getGroupInfoCached fetches group info with database caching to avoid excessive API calls.
func (c *Client) getGroupInfoCached(ctx context.Context, groupJID JID) (string, error) {
	// try to load from database first
	chatJID := c.normalizeJID(ctx, groupJID).String()
	existingChat, err := c.msgRepo.GetChatByJID(ctx, chatJID)
	if err == nil && existingChat != nil && existingChat.PushName != "" {
		c.log.Debugf("Using cached group name for %s: %s", groupJID, existingChat.PushName)
		return existingChat.PushName, nil
	}

	// fetch from API
	groupInfo, err := c.wa.GroupInfo(ctx, groupJID)
	if err != nil {
		return "", err
	}

	return groupInfo.Name, nil
}

// getSenderPushName returns the sender's display name.
// It tries PushName from the message first, then falls back to the adapter's
// contact lookup for groups.
func (c *Client) getSenderPushName(ctx context.Context, senderJID JID, messagePushName string, isGroup bool, isFromMe bool) string {
	if isFromMe {
		return ""
	}

	if messagePushName != "" {
		return messagePushName
	}

	if isGroup {
		if info, ok := c.wa.LookupContact(ctx, senderJID); ok {
			// priority: PushName > FullName > BusinessName
			if info.PushName != "" {
				return info.PushName
			} else if info.FullName != "" {
				return info.FullName
			} else if info.BusinessName != "" {
				return info.BusinessName
			}
		}
	}

	return ""
}

// getChatInfo returns display names for a chat.
// For groups it returns the group name. For DMs it returns both push name and contact name.
func (c *Client) getChatInfo(ctx context.Context, chatJID JID, isGroup bool, messagePushName string) (pushName string, contactName string) {
	if isGroup {
		groupName, err := c.getGroupInfoCached(ctx, chatJID)
		if err != nil {
			c.log.Debugf("Failed to get group info for %s: %v", chatJID, err)
			return "", ""
		}
		return groupName, ""
	}

	if info, ok := c.wa.LookupContact(ctx, chatJID); ok {
		// priority: FullName (saved contact) > FirstName > BusinessName
		if info.FullName != "" {
			contactName = info.FullName
		} else if info.FirstName != "" {
			contactName = info.FirstName
		} else if info.BusinessName != "" {
			contactName = info.BusinessName
		}
	}

	if messagePushName != "" {
		pushName = messagePushName
	}

	return pushName, contactName
}

// processMessageData saves a message and its associated chat to the database.
func (c *Client) processMessageData(ctx context.Context, data messageData) error {
	chatJID := c.normalizeJID(ctx, data.ChatJID).String()
	senderJID := c.normalizeJID(ctx, data.SenderJID).String()

	chatPushName, chatContactName := c.getChatInfo(ctx, data.ChatJID, data.IsGroup, data.PushName)

	chat := messaging.Chat{
		JID:             chatJID,
		PushName:        chatPushName,
		ContactName:     chatContactName,
		LastMessageTime: data.Timestamp,
		IsGroup:         data.IsGroup,
	}

	if err := c.msgRepo.SaveChat(ctx, chat); err != nil {
		c.log.Errorf("Failed to save chat %s: %v", chatJID, err)
		return err
	}

	msg := messaging.Message{
		ID:                  data.MessageID,
		ChatJID:             chatJID,
		SenderJID:           senderJID,
		Text:                data.Text,
		Timestamp:           data.Timestamp,
		IsFromMe:            data.IsFromMe,
		MessageType:         data.MessageType,
		QuotedMessageID:     data.QuotedMessageID,
		IsViewOnce:          data.IsViewOnce,
		IsEphemeral:         data.IsEphemeral,
		EphemeralExpiration: data.EphemeralExpiration,
		VCardContent:        data.VCardContent,
		LocationLat:         data.LocationLat,
		LocationLng:         data.LocationLng,
		LocationName:        data.LocationName,
		LocationAddress:     data.LocationAddress,
	}

	if err := c.msgRepo.SaveMessage(ctx, msg); err != nil {
		c.log.Errorf("Failed to save message %s in chat %s: %v",
			data.MessageID, chatJID, err)
		return err
	}

	senderPushName := c.getSenderPushName(ctx, data.SenderJID, data.PushName, data.IsGroup, data.IsFromMe)
	if senderPushName != "" {
		pushNames := map[string]string{data.SenderJID.String(): senderPushName}
		if err := c.msgRepo.SavePushNames(ctx, pushNames); err != nil {
			c.log.Debugf("Failed to save push name for %s: %v", data.SenderJID, err)
		}
	}

	c.log.Infof("Saved message %s from %s (IsFromMe=%v, Type=%s)",
		data.MessageID, data.SenderJID, data.IsFromMe, data.MessageType)

	return nil
}
