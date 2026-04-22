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
	case whatsapp.MediaUnknown:
		// leave default "media" label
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

// -----------------------------------------------------------------------------
// Phase 5 fixtures — one constructor per new domain Event variant. Each takes
// the minimum meaningful arguments and fills Timestamp with time.Now() unless
// an explicit `at time.Time` is required by the scenario (receipt timelines,
// edit timelines). Callers needing custom values mutate the returned struct.
// -----------------------------------------------------------------------------

// NewReceiptUpdate builds a ReceiptUpdate event.
func NewReceiptUpdate(chatJID, senderJID string, messageIDs []string, typ string, at time.Time) whatsapp.ReceiptUpdate {
	return whatsapp.ReceiptUpdate{
		ChatJID:    whatsapp.MustParseJID(chatJID),
		SenderJID:  whatsapp.MustParseJID(senderJID),
		MessageIDs: messageIDs,
		Timestamp:  at,
		Type:       typ,
	}
}

// NewPresenceUpdate builds a PresenceUpdate event.
func NewPresenceUpdate(fromJID string, unavailable bool, lastSeen time.Time) whatsapp.PresenceUpdate {
	return whatsapp.PresenceUpdate{
		FromJID:     whatsapp.MustParseJID(fromJID),
		Unavailable: unavailable,
		LastSeen:    lastSeen,
	}
}

// NewTypingUpdate builds a TypingUpdate event. media may be "" or "audio".
func NewTypingUpdate(chatJID, fromJID, state, media string) whatsapp.TypingUpdate {
	return whatsapp.TypingUpdate{
		ChatJID: whatsapp.MustParseJID(chatJID),
		FromJID: whatsapp.MustParseJID(fromJID),
		State:   state,
		Media:   media,
	}
}

// NewGroupMemberEvent builds a GroupMemberEvent.
func NewGroupMemberEvent(groupJID, actorJID, action string, members []string, at time.Time) whatsapp.GroupMemberEvent {
	out := whatsapp.GroupMemberEvent{
		GroupJID:  whatsapp.MustParseJID(groupJID),
		ActorJID:  whatsapp.MustParseJID(actorJID),
		Timestamp: at,
		Action:    action,
		Members:   make([]whatsapp.JID, 0, len(members)),
	}
	for _, m := range members {
		out.Members = append(out.Members, whatsapp.MustParseJID(m))
	}
	return out
}

// NewGroupMetaEvent builds a GroupMetaEvent.
func NewGroupMetaEvent(groupJID, actorJID, changeType, newValue string, at time.Time) whatsapp.GroupMetaEvent {
	return whatsapp.GroupMetaEvent{
		GroupJID:   whatsapp.MustParseJID(groupJID),
		ActorJID:   whatsapp.MustParseJID(actorJID),
		Timestamp:  at,
		ChangeType: changeType,
		NewValue:   newValue,
	}
}

// NewCallEvent builds a CallEvent.
func NewCallEvent(callID, chatJID, callerJID, typ, reason string, at time.Time) whatsapp.CallEvent {
	return whatsapp.CallEvent{
		CallID:    callID,
		ChatJID:   whatsapp.MustParseJID(chatJID),
		CallerJID: whatsapp.MustParseJID(callerJID),
		Timestamp: at,
		Type:      typ,
		Reason:    reason,
	}
}

// NewAppStateEvent builds an AppStateEvent.
func NewAppStateEvent(chatJID, action, value string, at time.Time) whatsapp.AppStateEvent {
	return whatsapp.AppStateEvent{
		ChatJID:   whatsapp.MustParseJID(chatJID),
		Timestamp: at,
		Action:    action,
		Value:     value,
	}
}

// NewLabelEvent builds a LabelEvent. chatJID and messageID may be empty when
// not relevant to the action.
func NewLabelEvent(labelID, chatJID, messageID, action string, at time.Time) whatsapp.LabelEvent {
	out := whatsapp.LabelEvent{
		LabelID:   labelID,
		MessageID: messageID,
		Timestamp: at,
		Action:    action,
	}
	if chatJID != "" {
		out.ChatJID = whatsapp.MustParseJID(chatJID)
	}
	return out
}

// NewBlocklistUpdate builds a BlocklistUpdate from a slice of (jid, action) pairs.
func NewBlocklistUpdate(changes []whatsapp.BlocklistChange, at time.Time) whatsapp.BlocklistUpdate {
	return whatsapp.BlocklistUpdate{
		Timestamp: at,
		Changes:   changes,
	}
}

// NewIdentityChange builds an IdentityChange event.
func NewIdentityChange(jid string, implicit bool, at time.Time) whatsapp.IdentityChange {
	return whatsapp.IdentityChange{
		JID:       whatsapp.MustParseJID(jid),
		Timestamp: at,
		Implicit:  implicit,
	}
}

// NewPrivacyChange builds a PrivacySettingsChange event.
func NewPrivacyChange(changed map[string]string, at time.Time) whatsapp.PrivacySettingsChange {
	return whatsapp.PrivacySettingsChange{
		Timestamp: at,
		Changed:   changed,
	}
}

// NewNewsletterEvent builds a NewsletterEvent.
func NewNewsletterEvent(newsletterJID, eventKind string, at time.Time) whatsapp.NewsletterEvent {
	return whatsapp.NewsletterEvent{
		NewsletterJID: whatsapp.MustParseJID(newsletterJID),
		Timestamp:     at,
		EventKind:     eventKind,
	}
}

// NewConnectionEvent builds a ConnectionEvent. selfJID may be "" when unknown.
func NewConnectionEvent(kind, reason, selfJID string, at time.Time) whatsapp.ConnectionEvent {
	out := whatsapp.ConnectionEvent{
		Timestamp: at,
		Kind:      kind,
		Reason:    reason,
	}
	if selfJID != "" {
		out.SelfJID = whatsapp.MustParseJID(selfJID)
	}
	return out
}

// NewMessageEdit builds a MessageEdit event.
func NewMessageEdit(id, targetID, chatJID, senderJID, newContent string, at time.Time) whatsapp.MessageEdit {
	return whatsapp.MessageEdit{
		ID:         id,
		TargetID:   targetID,
		ChatJID:    whatsapp.MustParseJID(chatJID),
		SenderJID:  whatsapp.MustParseJID(senderJID),
		NewContent: newContent,
		EditedAt:   at,
	}
}

// NewMessageRevoke builds a MessageRevoke event.
func NewMessageRevoke(targetID, chatJID, senderJID string, at time.Time) whatsapp.MessageRevoke {
	return whatsapp.MessageRevoke{
		TargetID:  targetID,
		ChatJID:   whatsapp.MustParseJID(chatJID),
		SenderJID: whatsapp.MustParseJID(senderJID),
		RevokedAt: at,
	}
}

// NewReactionEvent builds a ReactionEvent. emoji == "" represents removal.
func NewReactionEvent(targetID, chatJID, senderJID, emoji string, at time.Time) whatsapp.ReactionEvent {
	return whatsapp.ReactionEvent{
		TargetID:  targetID,
		ChatJID:   whatsapp.MustParseJID(chatJID),
		SenderJID: whatsapp.MustParseJID(senderJID),
		Emoji:     emoji,
		Timestamp: at,
	}
}

// NewPollCreated builds a PollCreated event.
func NewPollCreated(messageID, chatJID, senderJID, question string, options []string, at time.Time) whatsapp.PollCreated {
	return whatsapp.PollCreated{
		MessageID: messageID,
		ChatJID:   whatsapp.MustParseJID(chatJID),
		SenderJID: whatsapp.MustParseJID(senderJID),
		Timestamp: at,
		Question:  question,
		Options:   options,
	}
}

// NewPollVoted builds a PollVoted event.
func NewPollVoted(pollMessageID, chatJID, voterJID string, selectedIndices []int, at time.Time) whatsapp.PollVoted {
	return whatsapp.PollVoted{
		PollMessageID:   pollMessageID,
		ChatJID:         whatsapp.MustParseJID(chatJID),
		VoterJID:        whatsapp.MustParseJID(voterJID),
		Timestamp:       at,
		SelectedIndices: selectedIndices,
	}
}
