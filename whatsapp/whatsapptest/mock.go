// Package whatsapptest provides a handwritten MockWhatsAppClient that
// satisfies whatsapp.WhatsAppClient for use in tests. It is deliberately
// self-contained: only the domain whatsapp package is imported — never the
// whatsmeow adapter, never whatsmeow itself.
//
// Per Phase 3 D-16, test consumers import whatsapp-mcp/whatsapp/whatsapptest;
// production code never does.
package whatsapptest

import (
	"context"

	"whatsapp-mcp/whatsapp"
)

// MockWhatsAppClient is a handwritten mock of whatsapp.WhatsAppClient.
// Each interface method has a matching *Fn function-field override; when the
// field is nil, the method returns a sensible zero-value default. Tests set
// only the fields they care about.
//
// Send-side methods (SendText, SendMedia, React, Edit, Revoke, SendPollCreate,
// SendPollVote, SendContact, SendLocation) additionally record their last
// invocation arguments on exported LastXxx pointer fields (D-12). This lets
// tests assert on the most recently sent payload without wiring an XxxFn.
//
// SetEventHandler captures the provided handler in the `handler` field; tests
// drive domain event dispatch by calling Emit(evt), which invokes the
// captured handler. No mutex is used — Phase 3 tests are single-goroutine.
type MockWhatsAppClient struct {
	// Lifecycle
	ConnectFn      func() error
	DisconnectFn   func()
	IsLoggedInFn   func() bool
	GetQRChannelFn func(ctx context.Context) (<-chan whatsapp.QRItem, error)

	// Messaging (D-08 breaking change: SendText takes TextSend DTO)
	SendTextFn        func(ctx context.Context, chat whatsapp.JID, msg whatsapp.TextSend) (whatsapp.SendResult, error)
	LastSendText      *whatsapp.TextSend
	DecryptPollVoteFn func(ctx context.Context, msg whatsapp.IncomingMessage) (whatsapp.PollVoteResult, error)

	// New senders (D-01..D-04). Each method records its last call on the
	// LastXxx field before delegating to the corresponding Fn override.
	SendMediaFn   func(ctx context.Context, chat whatsapp.JID, msg whatsapp.MediaUpload) (whatsapp.SendResult, error)
	LastSendMedia *whatsapp.MediaUpload

	ReactFn         func(ctx context.Context, target whatsapp.MessageRef, emoji string) (whatsapp.SendResult, error)
	LastReactTarget *whatsapp.MessageRef
	LastReactEmoji  string

	EditFn         func(ctx context.Context, target whatsapp.MessageRef, newText string) (whatsapp.SendResult, error)
	LastEditTarget *whatsapp.MessageRef
	LastEditText   string

	RevokeFn         func(ctx context.Context, target whatsapp.MessageRef) (whatsapp.SendResult, error)
	LastRevokeTarget *whatsapp.MessageRef

	SendPollCreateFn   func(ctx context.Context, chat whatsapp.JID, msg whatsapp.PollCreate) (whatsapp.SendResult, error)
	LastSendPollCreate *whatsapp.PollCreate

	SendPollVoteFn     func(ctx context.Context, target whatsapp.MessageRef, vote whatsapp.PollVote) (whatsapp.SendResult, error)
	LastSendPollVote   *whatsapp.PollVote
	LastPollVoteTarget *whatsapp.MessageRef

	SendContactFn   func(ctx context.Context, chat whatsapp.JID, msg whatsapp.ContactSend) (whatsapp.SendResult, error)
	LastSendContact *whatsapp.ContactSend

	SendLocationFn   func(ctx context.Context, chat whatsapp.JID, msg whatsapp.LocationSend) (whatsapp.SendResult, error)
	LastSendLocation *whatsapp.LocationSend

	// History
	RequestHistorySyncFn func(ctx context.Context, last whatsapp.LastKnownMessage, count int) error

	// Identity / resolvers (D-03)
	OwnJIDFn         func(ctx context.Context) (whatsapp.JID, error)
	OwnPushNameFn    func() string
	ResolveLIDtoPNFn func(ctx context.Context, lid whatsapp.JID) (whatsapp.JID, error)
	LookupContactFn  func(ctx context.Context, jid whatsapp.JID) (whatsapp.Contact, bool)

	// Group / user info
	GroupInfoFn      func(ctx context.Context, group whatsapp.JID) (whatsapp.GroupInfo, error)
	UserInfoFn       func(ctx context.Context, jids []whatsapp.JID) (map[whatsapp.JID]whatsapp.UserInfo, error)
	ProfilePictureFn func(ctx context.Context, jid whatsapp.JID, preview bool) (whatsapp.ProfilePicture, error)

	// Media
	DownloadFn func(ctx context.Context, ref whatsapp.MediaRef) ([]byte, error)

	// handler is the currently-registered domain event handler.
	handler func(whatsapp.Event)
}

// --- Lifecycle ---

// Connect delegates to ConnectFn if set; otherwise returns nil.
func (m *MockWhatsAppClient) Connect() error {
	if m.ConnectFn != nil {
		return m.ConnectFn()
	}
	return nil
}

// Disconnect delegates to DisconnectFn if set; otherwise is a no-op.
func (m *MockWhatsAppClient) Disconnect() {
	if m.DisconnectFn != nil {
		m.DisconnectFn()
	}
}

// IsLoggedIn delegates to IsLoggedInFn if set; otherwise returns false.
func (m *MockWhatsAppClient) IsLoggedIn() bool {
	if m.IsLoggedInFn != nil {
		return m.IsLoggedInFn()
	}
	return false
}

// GetQRChannel delegates to GetQRChannelFn if set; otherwise returns a nil
// closed channel and nil error.
func (m *MockWhatsAppClient) GetQRChannel(ctx context.Context) (<-chan whatsapp.QRItem, error) {
	if m.GetQRChannelFn != nil {
		return m.GetQRChannelFn(ctx)
	}
	ch := make(chan whatsapp.QRItem)
	close(ch)
	return ch, nil
}

// --- Messaging ---

// SendText records msg on LastSendText then delegates to SendTextFn if set;
// otherwise returns zero SendResult and nil error. D-08 breaking change:
// signature accepts a TextSend DTO instead of a bare string.
func (m *MockWhatsAppClient) SendText(ctx context.Context, chat whatsapp.JID, msg whatsapp.TextSend) (whatsapp.SendResult, error) {
	m.LastSendText = &msg
	if m.SendTextFn != nil {
		return m.SendTextFn(ctx, chat, msg)
	}
	return whatsapp.SendResult{}, nil
}

// SendMedia records msg on LastSendMedia then delegates to SendMediaFn if set.
func (m *MockWhatsAppClient) SendMedia(ctx context.Context, chat whatsapp.JID, msg whatsapp.MediaUpload) (whatsapp.SendResult, error) {
	m.LastSendMedia = &msg
	if m.SendMediaFn != nil {
		return m.SendMediaFn(ctx, chat, msg)
	}
	return whatsapp.SendResult{}, nil
}

// React records target/emoji then delegates to ReactFn if set. D-02.
func (m *MockWhatsAppClient) React(ctx context.Context, target whatsapp.MessageRef, emoji string) (whatsapp.SendResult, error) {
	m.LastReactTarget = &target
	m.LastReactEmoji = emoji
	if m.ReactFn != nil {
		return m.ReactFn(ctx, target, emoji)
	}
	return whatsapp.SendResult{}, nil
}

// Edit records target/newText then delegates to EditFn if set. D-02.
func (m *MockWhatsAppClient) Edit(ctx context.Context, target whatsapp.MessageRef, newText string) (whatsapp.SendResult, error) {
	m.LastEditTarget = &target
	m.LastEditText = newText
	if m.EditFn != nil {
		return m.EditFn(ctx, target, newText)
	}
	return whatsapp.SendResult{}, nil
}

// Revoke records target then delegates to RevokeFn if set. D-02.
func (m *MockWhatsAppClient) Revoke(ctx context.Context, target whatsapp.MessageRef) (whatsapp.SendResult, error) {
	m.LastRevokeTarget = &target
	if m.RevokeFn != nil {
		return m.RevokeFn(ctx, target)
	}
	return whatsapp.SendResult{}, nil
}

// SendPollCreate records msg then delegates to SendPollCreateFn if set. D-03.
func (m *MockWhatsAppClient) SendPollCreate(ctx context.Context, chat whatsapp.JID, msg whatsapp.PollCreate) (whatsapp.SendResult, error) {
	m.LastSendPollCreate = &msg
	if m.SendPollCreateFn != nil {
		return m.SendPollCreateFn(ctx, chat, msg)
	}
	return whatsapp.SendResult{}, nil
}

// SendPollVote records target+vote then delegates to SendPollVoteFn if set. D-03.
func (m *MockWhatsAppClient) SendPollVote(ctx context.Context, target whatsapp.MessageRef, vote whatsapp.PollVote) (whatsapp.SendResult, error) {
	m.LastPollVoteTarget = &target
	m.LastSendPollVote = &vote
	if m.SendPollVoteFn != nil {
		return m.SendPollVoteFn(ctx, target, vote)
	}
	return whatsapp.SendResult{}, nil
}

// SendContact records msg then delegates to SendContactFn if set. D-04.
func (m *MockWhatsAppClient) SendContact(ctx context.Context, chat whatsapp.JID, msg whatsapp.ContactSend) (whatsapp.SendResult, error) {
	m.LastSendContact = &msg
	if m.SendContactFn != nil {
		return m.SendContactFn(ctx, chat, msg)
	}
	return whatsapp.SendResult{}, nil
}

// SendLocation records msg then delegates to SendLocationFn if set. D-04.
func (m *MockWhatsAppClient) SendLocation(ctx context.Context, chat whatsapp.JID, msg whatsapp.LocationSend) (whatsapp.SendResult, error) {
	m.LastSendLocation = &msg
	if m.SendLocationFn != nil {
		return m.SendLocationFn(ctx, chat, msg)
	}
	return whatsapp.SendResult{}, nil
}

// DecryptPollVote delegates to DecryptPollVoteFn if set; otherwise returns
// zero PollVoteResult and nil error.
func (m *MockWhatsAppClient) DecryptPollVote(ctx context.Context, msg whatsapp.IncomingMessage) (whatsapp.PollVoteResult, error) {
	if m.DecryptPollVoteFn != nil {
		return m.DecryptPollVoteFn(ctx, msg)
	}
	return whatsapp.PollVoteResult{}, nil
}

// --- History ---

// RequestHistorySync delegates to RequestHistorySyncFn if set; otherwise
// returns nil.
func (m *MockWhatsAppClient) RequestHistorySync(ctx context.Context, last whatsapp.LastKnownMessage, count int) error {
	if m.RequestHistorySyncFn != nil {
		return m.RequestHistorySyncFn(ctx, last, count)
	}
	return nil
}

// --- Identity / resolvers ---

// OwnJID delegates to OwnJIDFn if set; otherwise returns zero JID and nil error.
func (m *MockWhatsAppClient) OwnJID(ctx context.Context) (whatsapp.JID, error) {
	if m.OwnJIDFn != nil {
		return m.OwnJIDFn(ctx)
	}
	return whatsapp.JID{}, nil
}

// OwnPushName delegates to OwnPushNameFn if set; otherwise returns "".
func (m *MockWhatsAppClient) OwnPushName() string {
	if m.OwnPushNameFn != nil {
		return m.OwnPushNameFn()
	}
	return ""
}

// ResolveLIDtoPN delegates to ResolveLIDtoPNFn if set; otherwise returns the
// input unchanged with nil error (matches adapter's "fall through on error" semantics).
func (m *MockWhatsAppClient) ResolveLIDtoPN(ctx context.Context, lid whatsapp.JID) (whatsapp.JID, error) {
	if m.ResolveLIDtoPNFn != nil {
		return m.ResolveLIDtoPNFn(ctx, lid)
	}
	return lid, nil
}

// LookupContact delegates to LookupContactFn if set; otherwise returns zero
// Contact and false.
func (m *MockWhatsAppClient) LookupContact(ctx context.Context, jid whatsapp.JID) (whatsapp.Contact, bool) {
	if m.LookupContactFn != nil {
		return m.LookupContactFn(ctx, jid)
	}
	return whatsapp.Contact{}, false
}

// --- Group / user info ---

// GroupInfo delegates to GroupInfoFn if set; otherwise returns zero GroupInfo
// and nil error.
func (m *MockWhatsAppClient) GroupInfo(ctx context.Context, group whatsapp.JID) (whatsapp.GroupInfo, error) {
	if m.GroupInfoFn != nil {
		return m.GroupInfoFn(ctx, group)
	}
	return whatsapp.GroupInfo{}, nil
}

// UserInfo delegates to UserInfoFn if set; otherwise returns nil map and nil error.
func (m *MockWhatsAppClient) UserInfo(ctx context.Context, jids []whatsapp.JID) (map[whatsapp.JID]whatsapp.UserInfo, error) {
	if m.UserInfoFn != nil {
		return m.UserInfoFn(ctx, jids)
	}
	return nil, nil
}

// ProfilePicture delegates to ProfilePictureFn if set; otherwise returns zero
// ProfilePicture and nil error.
func (m *MockWhatsAppClient) ProfilePicture(ctx context.Context, jid whatsapp.JID, preview bool) (whatsapp.ProfilePicture, error) {
	if m.ProfilePictureFn != nil {
		return m.ProfilePictureFn(ctx, jid, preview)
	}
	return whatsapp.ProfilePicture{}, nil
}

// --- Media ---

// Download delegates to DownloadFn if set; otherwise returns nil, nil.
func (m *MockWhatsAppClient) Download(ctx context.Context, ref whatsapp.MediaRef) ([]byte, error) {
	if m.DownloadFn != nil {
		return m.DownloadFn(ctx, ref)
	}
	return nil, nil
}

// --- Events ---

// SetEventHandler stores fn as the current event handler. Use Emit to drive it.
func (m *MockWhatsAppClient) SetEventHandler(fn func(whatsapp.Event)) {
	m.handler = fn
}

// Emit invokes the registered event handler with evt, if any. Tests call this
// to drive whatsapp.Client's dispatcher without needing whatsmeow.
func (m *MockWhatsAppClient) Emit(evt whatsapp.Event) {
	if m.handler != nil {
		m.handler(evt)
	}
}

// Compile-time assertion that MockWhatsAppClient satisfies the full
// whatsapp.WhatsAppClient interface. Any new method added to the interface
// must be reflected here, or this line fails at build time.
var _ whatsapp.WhatsAppClient = (*MockWhatsAppClient)(nil)
