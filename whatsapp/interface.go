// Package whatsapp defines the domain-shaped WhatsApp boundary.
// Non-adapter packages depend on WhatsAppClient — never on the underlying
// whatsmeow library types directly. The whatsmeow-backed implementation
// lives in whatsapp/adapter/whatsmeow/.
package whatsapp

import "context"

// WhatsAppClient is the domain boundary for WhatsApp operations.
// The whatsmeow-backed adapter in whatsapp/adapter/whatsmeow/ is the only
// implementation that may import the whatsmeow library; all other callers
// depend on this interface.
type WhatsAppClient interface {
	// --- Lifecycle ---
	Connect() error
	Disconnect()
	IsLoggedIn() bool
	GetQRChannel(ctx context.Context) (<-chan QRItem, error)

	// --- Messaging ---

	// SendText sends a text message (optionally replying to a prior message
	// and/or with a per-send ephemeral expiration). D-08 breaking change:
	// replaced the prior (ctx, chat, text) signature with a TextSend DTO so
	// ReplyTo + Ephemeral are uniformly available across all send methods.
	SendText(ctx context.Context, chat JID, msg TextSend) (SendResult, error)

	// SendMedia sends a media message of type msg.Type (image/video/audio/
	// document/sticker). The adapter owns the upload flow (D-06) — callers
	// pass raw bytes in msg.Data. ViewOnce, Caption, FileName, ReplyTo and
	// Ephemeral are applied per D-05/D-07/D-09/D-10.
	SendMedia(ctx context.Context, chat JID, msg MediaUpload) (SendResult, error)

	// React sets or clears a reaction on target. Empty emoji clears the
	// reaction (WhatsApp semantics). D-02.
	React(ctx context.Context, target MessageRef, emoji string) (SendResult, error)

	// Edit replaces the body of target with newText. D-02. Only works on
	// messages sent by the local user within WhatsApp's edit window.
	Edit(ctx context.Context, target MessageRef, newText string) (SendResult, error)

	// Revoke deletes target for all recipients (whatsmeow BuildRevoke). D-02.
	Revoke(ctx context.Context, target MessageRef) (SendResult, error)

	// SendPollCreate sends a poll-creation message. D-03.
	SendPollCreate(ctx context.Context, chat JID, msg PollCreate) (SendResult, error)

	// SendPollVote casts votes against target (the poll-creation message).
	// D-03. Uses whatsmeow BuildPollVote internally.
	SendPollVote(ctx context.Context, target MessageRef, vote PollVote) (SendResult, error)

	// SendContact sends a vCard contact message. D-04.
	SendContact(ctx context.Context, chat JID, msg ContactSend) (SendResult, error)

	// SendLocation sends a location message. D-04.
	SendLocation(ctx context.Context, chat JID, msg LocationSend) (SendResult, error)

	// DecryptPollVote decrypts a poll-vote carried on an IncomingMessage
	// using the adapter's session keys (MSG-04, D-11). Returns the plaintext
	// option indices keyed by the poll-creation message ID. Implementation
	// lives in the whatsmeow adapter; other implementations (mock, future
	// adapters) should return (PollVoteResult{}, nil) when they do not
	// support poll decryption so callers can degrade gracefully.
	DecryptPollVote(ctx context.Context, msg IncomingMessage) (PollVoteResult, error)

	// --- History ---
	RequestHistorySync(ctx context.Context, last LastKnownMessage, count int) error

	// --- Own identity / resolvers (D-03) ---
	OwnJID(ctx context.Context) (JID, error)
	OwnPushName() string
	ResolveLIDtoPN(ctx context.Context, lid JID) (JID, error)
	LookupContact(ctx context.Context, jid JID) (Contact, bool)

	// --- Group / user info ---
	GroupInfo(ctx context.Context, group JID) (GroupInfo, error)
	UserInfo(ctx context.Context, jids []JID) (map[JID]UserInfo, error)
	ProfilePicture(ctx context.Context, jid JID, preview bool) (ProfilePicture, error)

	// --- Media (D-12) ---
	Download(ctx context.Context, ref MediaRef) ([]byte, error)

	// --- Events (D-05) ---
	SetEventHandler(fn func(Event))
}

// Interface assertion — keep the line present so changes to WhatsAppClient
// are caught at compile time, not at adapter-wiring time.
var _ interface{} = (*WhatsAppClient)(nil)
