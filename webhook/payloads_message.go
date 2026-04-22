package webhook

import "time"

// WebhookPayload represents the JSON structure sent to webhook endpoints.
// The Data field is payload-type specific; for message.* events it is
// populated with a MessageEventData value (see the type aliases below).
//
// Example JSON (envelope):
//
//	{
//	  "id": "01HN...",
//	  "event_type": "message.received",
//	  "timestamp": "2026-04-22T12:34:56Z",
//	  "data": { ... see MessageReceivedPayload ... }
//	}
//
// JSON tags are stable (additive-only). Renaming or removing any tag on this
// envelope is a backward-incompatible change and requires a new EventType
// (e.g. "message.received.v2").
type WebhookPayload struct {
	ID        string    `json:"id"`         // Event UUID
	EventType EventType `json:"event_type"` // e.g. EventMessageReceived / EventMessageSent
	Timestamp time.Time `json:"timestamp"`
	Data      any       `json:"data"` // payload struct (MessageEventData for message.* events)
}

// MessageEventData contains the message event details carried inside
// WebhookPayload.Data for message.* events.
//
// JSON tags are stable (additive-only). Renaming or removing a field is a
// breaking change and requires a new EventType (e.g. "message.received.v2").
type MessageEventData struct {
	MessageID         string          `json:"message_id"`
	ChatJID           string          `json:"chat_jid"`
	SenderJID         string          `json:"sender_jid"`
	Text              string          `json:"text"`
	Timestamp         time.Time       `json:"timestamp"`
	IsFromMe          bool            `json:"is_from_me"`
	MessageType       string          `json:"message_type"`
	ChatName          string          `json:"chat_name,omitempty"`
	SenderPushName    string          `json:"sender_push_name,omitempty"`
	SenderContactName string          `json:"sender_contact_name,omitempty"`
	IsGroup           bool            `json:"is_group"`
	MediaMetadata     *MediaReference `json:"media_metadata,omitempty"`

	// Phase 5 additive fields (MSG-01/MSG-05/MSG-06/MSG-07/MSG-03). All
	// omitempty — zero-value means "not set", existing consumers see the
	// same JSON they always saw.
	QuotedMessageID     string         `json:"quoted_message_id,omitempty"`
	IsViewOnce          bool           `json:"is_view_once,omitempty"`
	IsEphemeral         bool           `json:"is_ephemeral,omitempty"`
	EphemeralExpiration uint32         `json:"ephemeral_expiration,omitempty"`
	ReactionsSummary    map[string]int `json:"reactions_summary,omitempty"`
	EditedAt            *time.Time     `json:"edited_at,omitempty"`
	EditCount           int            `json:"edit_count,omitempty"`

	// Phase 5 plan 10 additive fields (MSG-08 contact / MSG-09 location).
	// All omitempty so existing consumers see identical JSON.
	VCardContent    string  `json:"vcard_content,omitempty"`
	LocationLat     float64 `json:"location_lat,omitempty"`
	LocationLng     float64 `json:"location_lng,omitempty"`
	LocationName    string  `json:"location_name,omitempty"`
	LocationAddress string  `json:"location_address,omitempty"`
}

// ReactionEventData is delivered on EventMessageReacted ("message.reacted").
// Empty Emoji represents an un-react (reaction removal).
type ReactionEventData struct {
	TargetMessageID string    `json:"target_message_id"`
	ChatJID         string    `json:"chat_jid"`
	SenderJID       string    `json:"sender_jid"`
	Emoji           string    `json:"emoji"`
	Timestamp       time.Time `json:"timestamp"`
}

// MessageReactedPayload is delivered on EventMessageReacted ("message.reacted").
type MessageReactedPayload = ReactionEventData

// MessageEditedPayload is delivered on EventMessageEdited ("message.edited").
// Reuses MessageEventData so the edited content + EditedAt ride on the same
// shape as a fresh message.
type MessageEditedPayload = MessageEventData

// MessageRevokedPayload is delivered on EventMessageRevoked ("message.revoked").
// Reuses MessageEventData (Text will typically be empty for a revoke).
type MessageRevokedPayload = MessageEventData

// MediaReference contains metadata about media attachments referenced by a
// message event. The actual binary is fetched via the API using MessageID.
type MediaReference struct {
	MessageID string `json:"message_id"` // Reference for API fetch
	FileName  string `json:"file_name"`
	FileSize  int64  `json:"file_size"`
	MimeType  string `json:"mime_type"`
	HasMedia  bool   `json:"has_media"`
}

// MessageReceivedPayload is delivered on EventMessageReceived ("message.received").
//
// It is a Go type alias of MessageEventData — the two are interchangeable at
// every call site. The alias exists so each EventType constant has a named,
// godoc-discoverable payload type that consumers can grep for.
//
// Example JSON:
//
//	{
//	  "id": "01HN...",
//	  "event_type": "message.received",
//	  "timestamp": "2026-04-22T12:34:56Z",
//	  "data": {
//	    "message_id": "3EB0...",
//	    "chat_jid": "5511999999999@s.whatsapp.net",
//	    "sender_jid": "5511999999999@s.whatsapp.net",
//	    "text": "hello",
//	    "timestamp": "2026-04-22T12:34:56Z",
//	    "is_from_me": false,
//	    "message_type": "text",
//	    "chat_name": "Alice",
//	    "sender_push_name": "Alice",
//	    "sender_contact_name": "Alice",
//	    "is_group": false
//	  }
//	}
//
// JSON tags are stable (additive-only). Renaming or removing a field is a
// breaking change and requires a new EventType (e.g. "message.received.v2").
type MessageReceivedPayload = MessageEventData

// MessageSentPayload is delivered on EventMessageSent ("message.sent").
//
// It is a Go type alias of MessageEventData (see MessageReceivedPayload). The
// primary semantic difference is is_from_me=true and the EventType on the
// envelope.
//
// Example JSON:
//
//	{
//	  "id": "01HN...",
//	  "event_type": "message.sent",
//	  "timestamp": "2026-04-22T12:34:56Z",
//	  "data": {
//	    "message_id": "3EB0...",
//	    "chat_jid": "5511999999999@s.whatsapp.net",
//	    "sender_jid": "5511999999999@s.whatsapp.net",
//	    "text": "hello",
//	    "timestamp": "2026-04-22T12:34:56Z",
//	    "is_from_me": true,
//	    "message_type": "text",
//	    "chat_name": "Alice",
//	    "is_group": false
//	  }
//	}
//
// JSON tags are stable (additive-only). Renaming or removing a field is a
// breaking change and requires a new EventType (e.g. "message.sent.v2").
type MessageSentPayload = MessageEventData
