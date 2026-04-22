package webhook

import "time"

// PresenceEventData carries presence / typing details for presence.* events.
// ChatJID is populated for typing events (chat-presence) and left empty for
// plain online/offline user-presence updates.
//
// JSON tags are stable (additive-only).
type PresenceEventData struct {
	FromJID   string    `json:"from_jid"`
	ChatJID   string    `json:"chat_jid,omitempty"`
	Timestamp time.Time `json:"timestamp"`
	State     string    `json:"state"` // "online"|"offline"|"composing"|"paused"
	Media     string    `json:"media,omitempty"` // "" | "audio" for typing
	LastSeen  time.Time `json:"last_seen,omitempty"`
}

type PresenceOnlinePayload  = PresenceEventData
type PresenceOfflinePayload = PresenceEventData
type PresenceTypingPayload  = PresenceEventData
