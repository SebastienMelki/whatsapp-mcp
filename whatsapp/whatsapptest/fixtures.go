package whatsapptest

import (
	"time"

	"whatsapp-mcp/whatsapp"
)

// NewTextMessageEvent builds a simple IncomingMessage event for a text-only message.
// chatJID and senderJID must be valid whatsapp JIDs (parseable by whatsapp.ParseJID).
func NewTextMessageEvent(id, chatJID, senderJID, text string, at time.Time) whatsapp.IncomingMessage {
	chat := whatsapp.MustParseJID(chatJID)
	sender := whatsapp.MustParseJID(senderJID)
	return whatsapp.IncomingMessage{
		ID:          id,
		Text:        text,
		MessageType: "text",
		ChatJID:     chat,
		SenderJID:   sender,
		Timestamp:   at,
		IsFromMe:    false,
		IsGroup:     chat.IsGroup(),
	}
}

// NewMediaMessageEvent builds an IncomingMessage with a populated Media *MediaRef.
// label is used as the IncomingMessage.Text (e.g. "[Image]", "[Video]").
func NewMediaMessageEvent(id, chatJID, senderJID, label string, ref whatsapp.MediaRef, at time.Time) whatsapp.IncomingMessage {
	chat := whatsapp.MustParseJID(chatJID)
	sender := whatsapp.MustParseJID(senderJID)
	mediaType := "media"
	switch ref.MediaType {
	case whatsapp.MediaImage:
		mediaType = "image"
	case whatsapp.MediaVideo:
		mediaType = "video"
	case whatsapp.MediaAudio:
		mediaType = "audio"
	case whatsapp.MediaDocument:
		mediaType = "document"
	case whatsapp.MediaSticker:
		mediaType = "sticker"
	}
	refCopy := ref
	return whatsapp.IncomingMessage{
		ID:          id,
		Text:        label,
		MessageType: mediaType,
		ChatJID:     chat,
		SenderJID:   sender,
		Timestamp:   at,
		IsFromMe:    false,
		IsGroup:     chat.IsGroup(),
		Media:       &refCopy,
	}
}

// NewHistorySyncBatchEvent builds a HistorySyncBatch with the given conversations.
// Pass an empty PushNames map by default; callers may mutate the returned value.
func NewHistorySyncBatchEvent(isOnDemand bool, convs ...whatsapp.HistoryConversation) whatsapp.HistorySyncBatch {
	return whatsapp.HistorySyncBatch{
		IsOnDemand:    isOnDemand,
		Conversations: convs,
		PushNames:     map[string]string{},
	}
}

// NewGroupInfoChangeEvent builds a GroupInfoChange event for the given group.
func NewGroupInfoChangeEvent(groupJID, name string, at time.Time) whatsapp.GroupInfoChange {
	return whatsapp.GroupInfoChange{
		JID:       whatsapp.MustParseJID(groupJID),
		Name:      name,
		Timestamp: at,
	}
}

// NewContactUpdateEvent builds a ContactUpdate event.
func NewContactUpdateEvent(jid, fullName, firstName string) whatsapp.ContactUpdate {
	return whatsapp.ContactUpdate{
		JID:       whatsapp.MustParseJID(jid),
		FullName:  fullName,
		FirstName: firstName,
	}
}

// NewPushNameUpdateEvent builds a PushNameUpdate event.
func NewPushNameUpdateEvent(jid, newPushName string) whatsapp.PushNameUpdate {
	return whatsapp.PushNameUpdate{
		JID:         whatsapp.MustParseJID(jid),
		NewPushName: newPushName,
	}
}

// NewConnectedEvent builds a Connected event.
func NewConnectedEvent(selfJID string) whatsapp.Connected {
	if selfJID == "" {
		return whatsapp.Connected{}
	}
	return whatsapp.Connected{SelfJID: whatsapp.MustParseJID(selfJID)}
}

// NewDisconnectedEvent builds a Disconnected event.
func NewDisconnectedEvent() whatsapp.Disconnected {
	return whatsapp.Disconnected{}
}
