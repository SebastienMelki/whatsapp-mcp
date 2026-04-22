package whatsapp

import "time"

// Event is the sealed marker interface for the domain WhatsApp event union.
// Implementations are restricted to the 9 concrete variants declared in this
// package (D-06). The unexported marker method isWhatsAppEvent() prevents
// external packages from adding variants.
type Event interface {
	isWhatsAppEvent()
}

// IncomingMessage is the domain event for a received or sent-from-self WhatsApp message.
//
// Phase 5 additive fields (QuotedMessageID, IsViewOnce, IsEphemeral,
// EphemeralExpiration, VCardContent, LocationLat/Lng/Name/Address) are
// optional; existing handlers ignore them and existing tests continue to
// pass unchanged. Fields are populated by the adapter translator when the
// underlying whatsmeow message carries the corresponding sub-payload.
type IncomingMessage struct {
	ID          string
	Text        string
	MessageType string
	PushName    string
	ChatJID     JID
	SenderJID   JID
	Timestamp   time.Time
	IsFromMe    bool
	IsGroup     bool
	Media       *MediaRef

	// Phase 5 additive fields (MSG-06..MSG-09). Zero-value means "not set".
	QuotedMessageID     string
	IsViewOnce          bool
	IsEphemeral         bool
	EphemeralExpiration uint32
	VCardContent        string
	LocationLat         float64
	LocationLng         float64
	LocationName        string
	LocationAddress     string
}

func (IncomingMessage) isWhatsAppEvent() {}

// HistoryConversation is one chat's slice of a HistorySyncBatch.
type HistoryConversation struct {
	ChatJID  JID
	Messages []IncomingMessage
}

// HistorySyncBatch carries a batch of history-sync messages delivered by WhatsApp.
type HistorySyncBatch struct {
	IsOnDemand    bool
	Conversations []HistoryConversation
	PushNames     map[string]string
}

func (HistorySyncBatch) isWhatsAppEvent() {}

// ContactUpdate is the domain event for a contact name update.
type ContactUpdate struct {
	JID       JID
	FullName  string
	FirstName string
}

func (ContactUpdate) isWhatsAppEvent() {}

// PushNameUpdate is the domain event for a push-name change.
type PushNameUpdate struct {
	JID         JID
	NewPushName string
}

func (PushNameUpdate) isWhatsAppEvent() {}

// GroupInfoChange is the domain event for a group metadata change.
type GroupInfoChange struct {
	JID       JID
	Name      string
	Timestamp time.Time
}

func (GroupInfoChange) isWhatsAppEvent() {}

// Connected is emitted when the adapter has established a WhatsApp session.
type Connected struct {
	SelfJID JID
}

func (Connected) isWhatsAppEvent() {}

// Disconnected is emitted when the adapter loses its WhatsApp session.
type Disconnected struct{}

func (Disconnected) isWhatsAppEvent() {}

// QRCode is emitted for each QR frame during unauthenticated pairing.
type QRCode struct {
	Code  string
	Event string
}

func (QRCode) isWhatsAppEvent() {}

// PairSuccess is emitted when device pairing completes successfully.
type PairSuccess struct{}

func (PairSuccess) isWhatsAppEvent() {}

// -----------------------------------------------------------------------------
// Phase 5 Event variants (every whatsmeow event category the adapter supports).
// Domain types only — no whatsmeow types leak across the package boundary.
// -----------------------------------------------------------------------------

// ReceiptUpdate is the domain event for a delivery/read/played receipt batch
// (EVENT-01). A single whatsmeow receipt may cover multiple MessageIDs from
// the same chat/sender, so they are carried as a slice.
type ReceiptUpdate struct {
	ChatJID    JID
	SenderJID  JID
	MessageIDs []string
	Timestamp  time.Time
	Type       string // "delivered" | "read" | "played" | "read-self"
}

func (ReceiptUpdate) isWhatsAppEvent() {}

// PresenceUpdate is the domain event for online/offline presence signals
// (EVENT-02). Webhook-only per D-08.
type PresenceUpdate struct {
	FromJID     JID
	Unavailable bool
	LastSeen    time.Time
}

func (PresenceUpdate) isWhatsAppEvent() {}

// TypingUpdate is the domain event for typing (chat-presence) signals
// (EVENT-02). Webhook-only per D-08. Media is "" for text composition or
// "audio" for voice-note recording.
type TypingUpdate struct {
	ChatJID JID
	FromJID JID
	State   string // "composing" | "paused"
	Media   string // "" | "audio"
}

func (TypingUpdate) isWhatsAppEvent() {}

// GroupMemberEvent is the domain event for a group membership change
// (EVENT-03). Action is one of: "added" | "removed" | "promoted" | "demoted"
// | "joined" | "left".
type GroupMemberEvent struct {
	GroupJID  JID
	ActorJID  JID
	Timestamp time.Time
	Action    string
	Members   []JID
}

func (GroupMemberEvent) isWhatsAppEvent() {}

// GroupMetaEvent is the domain event for a group metadata change (EVENT-03).
// ChangeType is one of: "subject" | "description" | "picture" | "announce"
// | "locked" | "ephemeral".
type GroupMetaEvent struct {
	GroupJID   JID
	ActorJID   JID
	Timestamp  time.Time
	ChangeType string
	NewValue   string
}

func (GroupMetaEvent) isWhatsAppEvent() {}

// CallEvent is the domain event for a WhatsApp call lifecycle transition
// (EVENT-05). Type is one of: "offer" | "accept" | "terminate" | "reject"
// | "offer_notice" | "relay_latency".
type CallEvent struct {
	CallID    string
	ChatJID   JID
	CallerJID JID
	Timestamp time.Time
	Type      string
	Reason    string
}

func (CallEvent) isWhatsAppEvent() {}

// AppStateEvent is the domain event for an app-state mutation (EVENT-06): pin,
// mute, archive, star, etc. Per D-10, the full action list is carried here
// via a single variant. Action examples: "pinned", "archived", "muted",
// "starred", "deleted", "read_all" — Value is action-specific (e.g. mute
// duration, true/false for boolean toggles).
type AppStateEvent struct {
	ChatJID   JID
	Timestamp time.Time
	Action    string
	Value     string
}

func (AppStateEvent) isWhatsAppEvent() {}

// LabelEvent is the domain event for a chat-label or message-label change
// (EVENT-06, label subtree). Action is one of: "associated" | "disassociated"
// | "edited".
type LabelEvent struct {
	LabelID    string
	ChatJID    JID
	MessageID  string
	Timestamp  time.Time
	Action     string
	LabelName  string
	LabelColor string
}

func (LabelEvent) isWhatsAppEvent() {}

// BlocklistUpdate is the domain event for a blocklist change (EVENT-07).
type BlocklistUpdate struct {
	Timestamp time.Time
	Changes   []BlocklistChange
}

func (BlocklistUpdate) isWhatsAppEvent() {}

// IdentityChange is the domain event for a contact identity key change
// (EVENT-08). Implicit distinguishes automatic trust-on-first-use updates
// from explicit manual re-verification.
type IdentityChange struct {
	JID       JID
	Timestamp time.Time
	Implicit  bool
}

func (IdentityChange) isWhatsAppEvent() {}

// PrivacySettingsChange is the domain event for a privacy-settings update
// (EVENT-08). Changed maps setting name to new value (e.g. "last_seen" →
// "contacts").
type PrivacySettingsChange struct {
	Timestamp time.Time
	Changed   map[string]string
}

func (PrivacySettingsChange) isWhatsAppEvent() {}

// NewsletterEvent is the domain event for newsletter / channel activity
// (EVENT-09). Per D-09, this is stub-and-route: a single variant carries
// all sub-event kinds. EventKind examples: "join" | "leave" | "mute_change"
// | "live_update".
type NewsletterEvent struct {
	NewsletterJID JID
	Timestamp     time.Time
	EventKind     string
}

func (NewsletterEvent) isWhatsAppEvent() {}

// ConnectionEvent is the domain event for connection-lifecycle transitions
// beyond the legacy Connected/Disconnected/PairSuccess (EVENT-04). Kind is
// one of: "connected" | "disconnected" | "logged_out" | "temp_banned" |
// "stream_replaced" | "stream_error" | "connect_failure" |
// "keepalive_timeout" | "keepalive_restored" | "client_outdated" | "paired"
// | "manual_reconnect_needed".
type ConnectionEvent struct {
	Timestamp  time.Time
	Kind       string
	SelfJID    JID
	Reason     string
	BanCode    int
	BanExpires time.Time
}

func (ConnectionEvent) isWhatsAppEvent() {}

// MessageEdit is the domain event for a message-edit ProtocolMessage (MSG-01).
// TargetID identifies the message being edited; ID is the edit event's own
// WhatsApp message ID.
type MessageEdit struct {
	ID         string
	TargetID   string
	ChatJID    JID
	SenderJID  JID
	NewContent string
	EditedAt   time.Time
}

func (MessageEdit) isWhatsAppEvent() {}

// MessageRevoke is the domain event for a revoke/delete ProtocolMessage
// (MSG-02).
type MessageRevoke struct {
	TargetID  string
	ChatJID   JID
	SenderJID JID
	RevokedAt time.Time
}

func (MessageRevoke) isWhatsAppEvent() {}

// ReactionEvent is the domain event for a reaction add/remove (MSG-03). An
// empty Emoji represents a reaction removal.
type ReactionEvent struct {
	TargetID  string
	ChatJID   JID
	SenderJID JID
	Emoji     string
	Timestamp time.Time
}

func (ReactionEvent) isWhatsAppEvent() {}

// PollCreated is the domain event for a poll-creation message (MSG-04).
type PollCreated struct {
	MessageID string
	ChatJID   JID
	SenderJID JID
	Timestamp time.Time
	Question  string
	Options   []string
}

func (PollCreated) isWhatsAppEvent() {}

// PollVoted is the domain event for a decrypted poll-vote (MSG-04, D-11).
//
// RawHashes is the adapter's decrypted output: each entry is a SHA-256 hash of
// the option_name the voter selected. It is resolved to SelectedIndices in the
// domain handler by looking up the matching poll_options rows (populated when
// the poll-creation message arrived). The hashes are required because the
// adapter does not hold the messaging repository and therefore cannot resolve
// hashes → indices itself.
//
// SelectedIndices is populated by the domain handler (handlePollVoted) after
// matching RawHashes against poll_options. 0-based indices into the original
// poll's Options slice.
type PollVoted struct {
	PollMessageID   string
	ChatJID         JID
	VoterJID        JID
	Timestamp       time.Time
	RawHashes       [][]byte
	SelectedIndices []int
}

func (PollVoted) isWhatsAppEvent() {}
