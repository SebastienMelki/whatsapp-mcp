// Package whatsmeowadapter is the ONLY package in this repo permitted to
// import go.mau.fi/whatsmeow. It implements whatsapp.WhatsAppClient by
// wrapping whatsmeow.Client.
package whatsmeowadapter

import (
	"context"
	"fmt"
	"os"
	"sync"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"

	"whatsapp-mcp/whatsapp"
)

// Config configures the whatsmeow-backed adapter.
type Config struct {
	// LogLevel is one of "DEBUG", "INFO", "WARN", "ERROR". Defaults to "INFO" when empty/invalid.
	LogLevel string
	// DataDir is the path to the WhatsApp session DB file (e.g. paths.WhatsAppAuthDBPath).
	DataDir string
	// LogPath is the path to the WhatsApp log file (e.g. paths.WhatsAppLogPath).
	LogPath string
}

// Adapter implements whatsapp.WhatsAppClient on top of whatsmeow.Client.
type Adapter struct {
	wa      *whatsmeow.Client
	log     *fileLogger // also satisfies whatsapp.Logger
	logFile *os.File

	mu    sync.Mutex
	onEvt func(whatsapp.Event)
}

// New constructs a whatsmeow-backed Adapter. It opens the session store at cfg.DataDir,
// fetches the first device, instantiates a whatsmeow.Client, and registers the
// raw event handler that translates whatsmeow events into domain whatsapp.Event.
func New(cfg Config) (*Adapter, error) {
	logLevel := cfg.LogLevel
	switch logLevel {
	case "DEBUG", "INFO", "WARN", "ERROR":
	default:
		logLevel = "INFO"
	}

	logFile, err := os.OpenFile(cfg.LogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0666)
	if err != nil {
		return nil, fmt.Errorf("failed to open log file: %w", err)
	}

	baseLogger := waLog.Stdout("whatsapp", logLevel, true)
	logger := &fileLogger{base: baseLogger, file: logFile}

	logger.Infof("Initializing WhatsApp adapter with log level: %s (logging to %s)", logLevel, cfg.LogPath)

	ctx := context.Background()

	container, err := sqlstore.New(
		ctx,
		"sqlite",
		"file:"+cfg.DataDir+"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)",
		logger,
	)
	if err != nil {
		_ = logFile.Close()
		return nil, fmt.Errorf("failed to create sqlstore: %w", err)
	}

	deviceStore, err := container.GetFirstDevice(ctx)
	if err != nil {
		_ = logFile.Close()
		return nil, fmt.Errorf("failed to get device: %w", err)
	}

	waClient := whatsmeow.NewClient(deviceStore, logger)

	a := &Adapter{
		wa:      waClient,
		log:     logger,
		logFile: logFile,
	}

	waClient.AddEventHandler(a.rawEventHandler)

	return a, nil
}

// Logger returns the adapter's logger as a domain whatsapp.Logger.
// The *fileLogger structurally satisfies whatsapp.Logger (matching 4 methods).
func (a *Adapter) Logger() whatsapp.Logger { return a.log }

// --- Lifecycle ---

// Connect establishes a connection to WhatsApp.
func (a *Adapter) Connect() error { return a.wa.Connect() }

// Disconnect closes the WhatsApp connection. It also closes the log file.
func (a *Adapter) Disconnect() {
	a.wa.Disconnect()
	if a.logFile != nil {
		if err := a.logFile.Close(); err != nil {
			a.log.base.Errorf("failed to close log file: %v", err)
		}
	}
}

// IsLoggedIn reports whether the adapter is logged in (has a persisted device ID).
func (a *Adapter) IsLoggedIn() bool { return a.wa.Store.ID != nil }

// GetQRChannel returns a domain channel of QR frames for unauthenticated pairing.
// A goroutine forwards and translates each whatsmeow.QRChannelItem to whatsapp.QRItem.
func (a *Adapter) GetQRChannel(ctx context.Context) (<-chan whatsapp.QRItem, error) {
	if a.IsLoggedIn() {
		return nil, fmt.Errorf("already logged in")
	}
	in, err := a.wa.GetQRChannel(ctx)
	if err != nil {
		return nil, err
	}
	out := make(chan whatsapp.QRItem)
	go func() {
		defer close(out)
		for item := range in {
			select {
			case out <- whatsapp.QRItem{Code: item.Code, Event: item.Event}:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, nil
}

// --- Messaging ---

// SendText sends a plain text message to chat.
func (a *Adapter) SendText(ctx context.Context, chat whatsapp.JID, text string) (whatsapp.SendResult, error) {
	target, err := types.ParseJID(chat.String())
	if err != nil {
		return whatsapp.SendResult{}, fmt.Errorf("invalid chat JID: %w", err)
	}
	resp, err := a.wa.SendMessage(ctx, target, &waE2E.Message{
		Conversation: proto.String(text),
	})
	if err != nil {
		return whatsapp.SendResult{}, err
	}
	return whatsapp.SendResult{
		ID:        resp.ID,
		Sender:    wrapJID(resp.Sender),
		Timestamp: resp.Timestamp,
	}, nil
}

// --- History ---

// RequestHistorySync sends a peer history-sync request anchored at last.
// The caller (domain whatsapp.Client) handles any wait-for-completion semantics.
func (a *Adapter) RequestHistorySync(ctx context.Context, last whatsapp.LastKnownMessage, count int) error {
	if a.wa.Store.ID == nil {
		return whatsapp.ErrNotLoggedIn
	}
	chatJID, err := types.ParseJID(last.ChatJID.String())
	if err != nil {
		return fmt.Errorf("invalid chat JID: %w", err)
	}
	anchor := &types.MessageInfo{
		MessageSource: types.MessageSource{
			Chat:     chatJID,
			IsFromMe: last.IsFromMe,
		},
		ID:        last.ID,
		Timestamp: last.Timestamp,
	}
	reqMsg := a.wa.BuildHistorySyncRequest(anchor, count)
	_, err = a.wa.SendMessage(ctx, a.wa.Store.ID.ToNonAD(), reqMsg, whatsmeow.SendRequestExtra{Peer: true})
	if err != nil {
		return fmt.Errorf("failed to send history sync request: %w", err)
	}
	return nil
}

// --- Own identity / resolvers ---

// OwnJID returns the adapter's own JID (non-AD form), or ErrNotLoggedIn if Store.ID is nil (Pitfall 1).
func (a *Adapter) OwnJID(ctx context.Context) (whatsapp.JID, error) {
	if a.wa.Store.ID == nil {
		return whatsapp.JID{}, whatsapp.ErrNotLoggedIn
	}
	return wrapJID(a.wa.Store.ID.ToNonAD()), nil
}

// OwnPushName returns the cached own push name. Empty before first sync.
func (a *Adapter) OwnPushName() string { return a.wa.Store.PushName }

// ResolveLIDtoPN resolves a LID to its phone-number JID, falling through unchanged on error.
func (a *Adapter) ResolveLIDtoPN(ctx context.Context, lid whatsapp.JID) (whatsapp.JID, error) {
	j, err := types.ParseJID(lid.String())
	if err != nil {
		return lid, nil
	}
	if a.wa.Store.LIDs == nil {
		return lid, nil
	}
	pn, err := a.wa.Store.LIDs.GetPNForLID(ctx, j)
	if err != nil || pn.IsEmpty() {
		return lid, nil
	}
	return wrapJID(pn), nil
}

// LookupContact returns the cached contact record for jid. Returns ok=false when
// the contact store is unavailable or the contact is not found.
func (a *Adapter) LookupContact(ctx context.Context, jid whatsapp.JID) (whatsapp.Contact, bool) {
	if a.wa.Store.Contacts == nil {
		return whatsapp.Contact{}, false
	}
	j, err := types.ParseJID(jid.String())
	if err != nil {
		return whatsapp.Contact{}, false
	}
	info, err := a.wa.Store.Contacts.GetContact(ctx, j)
	if err != nil || !info.Found {
		return whatsapp.Contact{}, false
	}
	return whatsapp.Contact{
		Found:        true,
		PushName:     info.PushName,
		FullName:     info.FullName,
		FirstName:    info.FirstName,
		BusinessName: info.BusinessName,
	}, true
}

// --- Group / user info ---

// GroupInfo returns group metadata.
func (a *Adapter) GroupInfo(ctx context.Context, group whatsapp.JID) (whatsapp.GroupInfo, error) {
	j, err := types.ParseJID(group.String())
	if err != nil {
		return whatsapp.GroupInfo{}, fmt.Errorf("invalid group JID: %w", err)
	}
	gi, err := a.wa.GetGroupInfo(ctx, j)
	if err != nil {
		return whatsapp.GroupInfo{}, err
	}
	participants := make([]whatsapp.JID, 0, len(gi.Participants))
	for _, p := range gi.Participants {
		participants = append(participants, wrapJID(p.JID))
	}
	return whatsapp.GroupInfo{
		JID:          wrapJID(gi.JID),
		Name:         gi.Name,
		Topic:        gi.Topic,
		Participants: participants,
	}, nil
}

// UserInfo returns per-user info for the given JIDs.
func (a *Adapter) UserInfo(ctx context.Context, jids []whatsapp.JID) (map[whatsapp.JID]whatsapp.UserInfo, error) {
	parsed := make([]types.JID, 0, len(jids))
	keyByString := make(map[string]whatsapp.JID, len(jids))
	for _, j := range jids {
		pj, err := types.ParseJID(j.String())
		if err != nil {
			continue
		}
		parsed = append(parsed, pj)
		keyByString[pj.String()] = j
	}
	raw, err := a.wa.GetUserInfo(ctx, parsed)
	if err != nil {
		return nil, err
	}
	out := make(map[whatsapp.JID]whatsapp.UserInfo, len(raw))
	for k, v := range raw {
		key, ok := keyByString[k.String()]
		if !ok {
			key = wrapJID(k)
		}
		out[key] = whatsapp.UserInfo{
			Status:    v.Status,
			PictureID: v.PictureID,
		}
	}
	return out, nil
}

// ProfilePicture returns the profile picture descriptor for jid.
// If no picture is set / unauthorized, returns an empty descriptor and nil error.
func (a *Adapter) ProfilePicture(ctx context.Context, jid whatsapp.JID, preview bool) (whatsapp.ProfilePicture, error) {
	j, err := types.ParseJID(jid.String())
	if err != nil {
		return whatsapp.ProfilePicture{}, fmt.Errorf("invalid JID: %w", err)
	}
	info, err := a.wa.GetProfilePictureInfo(ctx, j, &whatsmeow.GetProfilePictureParams{Preview: preview})
	if err != nil {
		return whatsapp.ProfilePicture{}, err
	}
	if info == nil {
		return whatsapp.ProfilePicture{}, nil
	}
	return whatsapp.ProfilePicture{URL: info.URL, ID: info.ID}, nil
}

// --- Events ---

// SetEventHandler installs fn as the domain event sink. rawEventHandler (registered
// at New time) invokes fn after translating each whatsmeow event.
func (a *Adapter) SetEventHandler(fn func(whatsapp.Event)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.onEvt = fn
}

// Download is implemented in download.go.
// rawEventHandler is implemented in translate.go.

// DecryptPollVote is the domain-interface entry point for standalone poll-vote
// decryption (MSG-04, D-11). In practice, live vote decryption runs via the
// adapter's internal translate_poll.decryptAndTranslatePollVote path — invoked
// from rawEventHandler when whatsmeow delivers a *events.Message carrying a
// PollUpdateMessage — so the domain does not call this method for the
// hot-path. The interface method exists so alternate WhatsAppClient
// implementations (mocks, future adapters) satisfy the contract, and so the
// call site is available for future batch/historical decryption if needed.
//
// The standalone path requires the original *events.Message (whatsmeow's
// DecryptPollVote consumes message-specific key material attached to the
// event envelope), which an IncomingMessage does not carry — the
// translate-time path is therefore the supported entry point. Returns a
// zero PollVoteResult + nil error to match the mock's not-implemented
// semantics so callers can degrade gracefully.
func (a *Adapter) DecryptPollVote(_ context.Context, _ whatsapp.IncomingMessage) (whatsapp.PollVoteResult, error) {
	return whatsapp.PollVoteResult{}, nil
}

// wrapJID converts a whatsmeow types.JID to a domain whatsapp.JID.
// Returns the zero JID on parse error (impossible for valid types.JID, but defensive).
func wrapJID(j types.JID) whatsapp.JID {
	if j.IsEmpty() {
		return whatsapp.JID{}
	}
	out, err := whatsapp.ParseJID(j.String())
	if err != nil {
		return whatsapp.JID{}
	}
	return out
}

// Compile-time assertion that *Adapter satisfies the domain interface.
// The authoritative test lives in adapter_test.go (Task 3).
var _ whatsapp.WhatsAppClient = (*Adapter)(nil)
