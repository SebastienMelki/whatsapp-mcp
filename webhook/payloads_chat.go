package webhook

import "time"

// ChatActionEventData carries app-state actions (pin/archive/mute/star/etc.)
// for chat.* events. Per D-10, all app-state actions share this shape.
//
// JSON tags are stable (additive-only).
type ChatActionEventData struct {
	ChatJID   string    `json:"chat_jid"`
	Timestamp time.Time `json:"timestamp"`
	Action    string    `json:"action"` // "pinned"|"unpinned"|"archived"|"unarchived"|"muted"|"unmuted"|"starred"|"unstarred"|"deleted"|"read_all"|"unread_all"
}

// LabelEventData carries label-association actions for label.* events.
// Kept in payloads_chat.go per D-10: labels are chat-axis app-state fallout.
type LabelEventData struct {
	LabelID    string    `json:"label_id"`
	ChatJID    string    `json:"chat_jid,omitempty"`
	MessageID  string    `json:"message_id,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
	Action     string    `json:"action"` // "associated"|"disassociated"|"edited"
	LabelName  string    `json:"label_name,omitempty"`
	LabelColor string    `json:"label_color,omitempty"`
}

type ChatPinnedPayload     = ChatActionEventData
type ChatUnpinnedPayload   = ChatActionEventData
type ChatArchivedPayload   = ChatActionEventData
type ChatUnarchivedPayload = ChatActionEventData
type ChatMutedPayload      = ChatActionEventData
type ChatUnmutedPayload    = ChatActionEventData
type ChatStarredPayload    = ChatActionEventData
type ChatUnstarredPayload  = ChatActionEventData
type ChatDeletedPayload    = ChatActionEventData
type ChatReadAllPayload    = ChatActionEventData
type ChatUnreadAllPayload  = ChatActionEventData

type LabelAssociatedPayload    = LabelEventData
type LabelDisassociatedPayload = LabelEventData
type LabelEditedPayload        = LabelEventData
