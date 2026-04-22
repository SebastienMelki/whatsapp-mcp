package whatsapp

import (
	"context"
	"time"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"whatsapp-mcp/storage/messaging"
)

// eventHandler processes all WhatsApp events from the client.
func (c *Client) eventHandler(evt any) {
	switch v := evt.(type) {
	case *events.Message:
		c.handleMessage(v)
	case *events.HistorySync:
		c.handleHistorySync(v)
	case *events.Contact:
		c.handleContact(v)
	case *events.PushName:
		c.handlePushName(v)
	case *events.Connected:
		c.log.Infof("Connected to WhatsApp (JID: %s)", c.wa.Store.ID)
	case *events.Disconnected:
		c.log.Warnf("Disconnected from WhatsApp")
	case *events.QR:
		// QR codes are handled externally via GetQRChannel
	case *events.PairSuccess:
		c.log.Infof("Successfully paired device")
	case *events.GroupInfo:
		c.handleGroupInfo(v)
	}
}

// normalizeJID converts any JID to canonical string format.
// For user JIDs, it prefers phone number format over LID to prevent duplicates.
// Groups, broadcasts, and newsletters are returned as-is.
func (c *Client) normalizeJID(jid types.JID) string {
	if jid.IsEmpty() {
		return ""
	}

	// groups, broadcasts, and newsletters don't have PN/LID variations
	if jid.Server == "g.us" || jid.Server == "broadcast" || jid.Server == "newsletter" {
		return jid.String()
	}

	// for LID JIDs (@lid), try to convert to phone number (PN) format
	// this prevents duplicate contacts for the same person
	if jid.Server == "lid" {
		ctx := context.Background()
		pnJID, err := c.wa.Store.LIDs.GetPNForLID(ctx, jid)
		if err == nil && !pnJID.IsEmpty() {
			// successfully converted LID to PN, use PN instead
			jid = pnJID
		}
		// if conversion fails, fall through to use LID
	}

	// normalize to non-AD format (removes companion device suffix)
	return jid.ToNonAD().String()
}

// messageData holds parsed message information for processing.
type messageData struct {
	MessageID   string
	ChatJID     types.JID
	SenderJID   types.JID
	Text        string
	Timestamp   time.Time
	IsFromMe    bool
	MessageType string
	PushName    string // sender's WhatsApp display name from message
	IsGroup     bool
}

// getGroupInfoCached fetches group info with database caching to avoid excessive API calls.
func (c *Client) getGroupInfoCached(ctx context.Context, groupJID types.JID) (string, error) {
	// try to load from database first
	chatJID := c.normalizeJID(groupJID)
	existingChat, err := c.msgRepo.GetChatByJID(ctx, chatJID)
	if err == nil && existingChat != nil && existingChat.PushName != "" {
		// use cached name
		c.log.Debugf("Using cached group name for %s: %s", groupJID, existingChat.PushName)
		return existingChat.PushName, nil
	}

	// fetch from API if not cached or empty
	groupInfo, err := c.wa.GetGroupInfo(ctx, groupJID)
	if err != nil {
		return "", err
	}

	return groupInfo.Name, nil
}

// getSenderPushName returns the sender's display name.
// It tries PushName from the message first, then falls back to the contact store for groups.
func (c *Client) getSenderPushName(ctx context.Context, senderJID types.JID, messagePushName string, isGroup bool, isFromMe bool) string {
	if isFromMe {
		return ""
	}

	if messagePushName != "" {
		return messagePushName
	}

	// for group messages, try contact store as fallback
	if isGroup && c.wa.Store.Contacts != nil {
		contactInfo, err := c.wa.Store.Contacts.GetContact(ctx, senderJID)
		if err == nil && contactInfo.Found {
			// priority: PushName > FullName > BusinessName
			if contactInfo.PushName != "" {
				return contactInfo.PushName
			} else if contactInfo.FullName != "" {
				return contactInfo.FullName
			} else if contactInfo.BusinessName != "" {
				return contactInfo.BusinessName
			}
		}
	}

	return ""
}

// getChatInfo returns display names for a chat.
// For groups it returns the group name. For DMs it returns both push name and contact name.
func (c *Client) getChatInfo(ctx context.Context, chatJID types.JID, isGroup bool, messagePushName string) (pushName string, contactName string) {
	if isGroup {
		// for groups, fetch group name (with caching)
		groupName, err := c.getGroupInfoCached(ctx, chatJID)
		if err != nil {
			c.log.Debugf("Failed to get group info for %s: %v", chatJID, err)
			return "", ""
		}
		return groupName, ""
	}

	// for DMs, get contact name from contact store
	if c.wa.Store.Contacts != nil {
		contactInfo, err := c.wa.Store.Contacts.GetContact(ctx, chatJID)
		if err == nil && contactInfo.Found {
			// priority: FullName (saved contact) > FirstName > BusinessName
			if contactInfo.FullName != "" {
				contactName = contactInfo.FullName
			} else if contactInfo.FirstName != "" {
				contactName = contactInfo.FirstName
			} else if contactInfo.BusinessName != "" {
				contactName = contactInfo.BusinessName
			}
		}
	}

	// for DMs, push name comes from the message (if not from me)
	if messagePushName != "" {
		pushName = messagePushName
	}

	return pushName, contactName
}

// processMessageData saves a message and its associated chat to the database.
func (c *Client) processMessageData(ctx context.Context, data messageData) error {
	// normalize JIDs to canonical format
	chatJID := c.normalizeJID(data.ChatJID)
	senderJID := c.normalizeJID(data.SenderJID)

	// get chat info (group name or DM contact/push names)
	chatPushName, chatContactName := c.getChatInfo(ctx, data.ChatJID, data.IsGroup, data.PushName)

	// save/update chat BEFORE message (for foreign key constraint)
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

	// save message
	msg := messaging.Message{
		ID:          data.MessageID,
		ChatJID:     chatJID,
		SenderJID:   senderJID,
		Text:        data.Text,
		Timestamp:   data.Timestamp,
		IsFromMe:    data.IsFromMe,
		MessageType: data.MessageType,
	}

	if err := c.msgRepo.SaveMessage(ctx, msg); err != nil {
		c.log.Errorf("Failed to save message %s in chat %s: %v",
			data.MessageID, chatJID, err)
		return err
	}

	// get and save sender push name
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
