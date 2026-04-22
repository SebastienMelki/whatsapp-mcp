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
	SendText(ctx context.Context, chat JID, text string) (SendResult, error)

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
