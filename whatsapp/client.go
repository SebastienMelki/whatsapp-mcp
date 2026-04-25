package whatsapp

import (
	"context"
	"fmt"
	"sync"
	"time"

	"whatsapp-mcp/config"
	"whatsapp-mcp/storage/messaging"
)

// WebhookManager defines the interface for webhook emission.
//
// EmitEvent is the generic path used by Phase 5+ handlers (receipts, groups,
// calls, ...): a plain-string event type (e.g. "receipt.delivered") plus an
// opaque payload struct that the delivery layer marshals to JSON. The domain
// package deliberately keeps the event-type parameter as `string` to avoid
// importing the webhook package (which itself depends on whatsapp for
// correlation-id plumbing — importing webhook from here would cycle).
type WebhookManager interface {
	EmitMessageEvent(msg messaging.MessageWithNames) error
	EmitEvent(ctx context.Context, eventType string, payload any) error
}

// Client is the thin domain orchestrator. It consumes a WhatsAppClient
// (adapter) plus storage / webhook / media config / logger, dispatches
// translated domain Events to per-category handlers, persists to msgRepo,
// emits webhook events, and drives media auto-download.
//
// Per D-09/D-10, the whatsmeow dependency lives exclusively in
// whatsapp/adapter/whatsmeow/. This struct's `wa` field is the domain
// WhatsAppClient interface — not a *whatsmeow.Client.
type Client struct {
	wa             WhatsAppClient
	msgRepo        messaging.Repository
	webhookManager WebhookManager // optional webhook manager
	mediaConfig    MediaConfig
	log            Logger

	ctx    context.Context    // client lifecycle context
	cancel context.CancelFunc // cancel function to stop all goroutines

	historySyncChans map[string]chan bool // tracks pending sync requests by chat JID
	historySyncMux   sync.Mutex           // protects the map

	// pendingMutationsTTL is how long an orphan edit/revoke/reaction lingers
	// in pending_mutations before PurgeStalePendingMutations reaps it.
	// Configurable via WAMCP_PENDING_MUTATIONS_TTL_HOURS; default 30 days
	// (MSG-13 / D-02). Set at construction time; never mutated.
	pendingMutationsTTL time.Duration

	// pendingMutationsSweepInterval is how often the TTL sweep goroutine runs
	// PurgeStalePendingMutations. Configurable via
	// WAMCP_PENDING_MUTATIONS_SWEEP_HOURS; default 24h. Zero disables the
	// sweep entirely (used by tests that want pure repo-level control).
	pendingMutationsSweepInterval time.Duration

	// sweepWG tracks the TTL sweep goroutine so Disconnect can wait for it
	// to exit cleanly after cancelling ctx (prevents goroutine leaks under
	// -race and avoids writes against a closed DB in tests).
	sweepWG sync.WaitGroup

	// sweepOnce guards startPendingMutationsSweep against repeat Connect()
	// calls — without it, every Connect spawns a fresh sweep goroutine and
	// leaks one per call. With it, the sweep is started exactly once for
	// the client's lifetime.
	sweepOnce sync.Once

	// Connection-lifecycle state surfaced to MCP callers (EVENT-04, EVENT-10).
	// Maintained by handleConnection; read via ConnectionState(). connMu guards
	// both lastConnectionState and lastConnectionTempBan.
	connMu                sync.Mutex
	lastConnectionState   string
	lastConnectionTempBan struct {
		Code    int
		Expires time.Time
	}
}

// NewClient constructs the domain orchestrator from an already-built adapter
// (typically whatsmeowadapter.New) and supporting deps.
//
// Per D-10, callers construct the adapter first and pass it here:
//
//	adapter, err := whatsmeowadapter.New(whatsmeowadapter.Config{...})
//	client, err := whatsapp.NewClient(adapter, msgRepo, webhookManager, mediaConfig, adapter.Logger())
func NewClient(
	wa WhatsAppClient,
	msgRepo messaging.Repository,
	webhookManager WebhookManager,
	mediaConfig MediaConfig,
	logger Logger,
) (*Client, error) {
	if wa == nil {
		return nil, fmt.Errorf("whatsapp.NewClient: wa is nil")
	}
	if logger == nil {
		return nil, fmt.Errorf("whatsapp.NewClient: logger is nil")
	}

	logger.Infof("Media auto-download: enabled=%v, max_size=%d MB, types=%v",
		mediaConfig.AutoDownloadEnabled,
		mediaConfig.AutoDownloadMaxSize/(1024*1024),
		getEnabledTypes(mediaConfig.AutoDownloadTypes))

	clientCtx, cancel := context.WithCancel(context.Background())

	c := &Client{
		wa:                            wa,
		msgRepo:                       msgRepo,
		webhookManager:                webhookManager,
		mediaConfig:                   mediaConfig,
		log:                           logger,
		ctx:                           clientCtx,
		cancel:                        cancel,
		historySyncChans:              make(map[string]chan bool),
		pendingMutationsTTL:           loadPendingMutationsTTL(),
		pendingMutationsSweepInterval: loadPendingMutationsSweepInterval(),
	}

	wa.SetEventHandler(c.dispatch)
	return c, nil
}

// runPendingMutationsSweep deletes pending_mutations rows whose ExpiresAt is
// before now and logs the count at debug level. Kept as a method so tests
// can invoke the sweep pathway directly without driving goroutine timing.
func (c *Client) runPendingMutationsSweep(ctx context.Context, now time.Time) {
	if c.msgRepo == nil {
		return
	}
	n, err := c.msgRepo.PurgeStalePendingMutations(ctx, now)
	if err != nil {
		c.log.Warnf("pending_mutations TTL sweep failed: %v", err)
		return
	}
	if n > 0 {
		c.log.Debugf("pending_mutations TTL sweep purged %d row(s) expired before %s", n, now.Format(time.RFC3339))
	}
}

// startPendingMutationsSweep runs one sweep immediately, then schedules a
// periodic sweep on c.pendingMutationsSweepInterval until c.ctx is cancelled.
// Returns immediately if the TTL or interval is zero (disabled). The
// goroutine is tracked by c.sweepWG so Disconnect can wait for it.
func (c *Client) startPendingMutationsSweep() {
	if c.pendingMutationsTTL <= 0 || c.pendingMutationsSweepInterval <= 0 {
		return
	}

	// one-shot sweep at startup — mirrors D-02 bullet 3 so stale rows are
	// cleared as soon as the client comes up, not only after the first tick.
	c.runPendingMutationsSweep(c.ctx, time.Now().Add(-c.pendingMutationsTTL))

	c.sweepWG.Add(1)
	go func() {
		defer c.sweepWG.Done()
		ticker := time.NewTicker(c.pendingMutationsSweepInterval)
		defer ticker.Stop()
		for {
			select {
			case <-c.ctx.Done():
				return
			case <-ticker.C:
				c.runPendingMutationsSweep(c.ctx, time.Now().Add(-c.pendingMutationsTTL))
			}
		}
	}()
}

// dispatch is invoked for each translated domain Event from the adapter.
// It type-switches on the sealed Event union and routes to per-category
// handlers. Replaces the old eventHandler(evt any) that switched on
// whatsmeow event types.
func (c *Client) dispatch(evt Event) {
	switch v := evt.(type) {
	case IncomingMessage:
		c.handleMessage(v)
	case HistorySyncBatch:
		c.handleHistorySync(v)
	case ContactUpdate:
		c.handleContact(v)
	case PushNameUpdate:
		c.handlePushName(v)
	case GroupInfoChange:
		c.handleGroupInfo(v)
	case ReceiptUpdate:
		c.handleReceipt(v)
	case PresenceUpdate:
		c.handlePresence(v)
	case TypingUpdate:
		c.handleTyping(v)
	case GroupMemberEvent:
		c.handleGroupMemberEvent(v)
	case GroupMetaEvent:
		c.handleGroupMetaEvent(v)
	case CallEvent:
		c.handleCall(v)
	case AppStateEvent:
		c.handleAppState(v)
	case LabelEvent:
		c.handleLabelEvent(v)
	case BlocklistUpdate:
		c.handleBlocklist(v)
	case IdentityChange:
		c.handleIdentity(v)
	case PrivacySettingsChange:
		c.handlePrivacy(v)
	case NewsletterEvent:
		c.handleNewsletter(v)
	case ConnectionEvent:
		c.handleConnection(v)
	case MessageEdit:
		c.handleMessageEdit(v)
	case MessageRevoke:
		c.handleMessageRevoke(v)
	case ReactionEvent:
		c.handleReaction(v)
	case PollCreated:
		c.handlePollCreated(v)
	case PollVoted:
		c.handlePollVoted(v)
	case Connected:
		c.log.Infof("Connected to WhatsApp (JID: %s)", v.SelfJID)
	case Disconnected:
		c.log.Warnf("Disconnected from WhatsApp")
	case QRCode:
		// QR codes are handled externally via GetQRChannel
	case PairSuccess:
		c.log.Infof("Successfully paired device")
	}
}

// IsLoggedIn reports whether the client is logged in.
func (c *Client) IsLoggedIn() bool { return c.wa.IsLoggedIn() }

// Connect establishes a connection to WhatsApp and kicks off the
// pending_mutations TTL sweep (D-02 bullet 3). Failure of the WhatsApp
// connection is returned unchanged; the sweep is started beforehand so
// stale rows are reaped even on short-lived connect failures, provided
// the caller eventually calls Disconnect.
func (c *Client) Connect() error {
	c.sweepOnce.Do(c.startPendingMutationsSweep)
	return c.wa.Connect()
}

// Disconnect cancels the client lifecycle context, waits for the TTL
// sweep goroutine to exit, and disconnects the adapter. The adapter owns
// log file ownership now; closing it happens there.
func (c *Client) Disconnect() {
	if c.cancel != nil {
		c.cancel()
	}
	c.sweepWG.Wait()
	c.wa.Disconnect()
}

// GetQRChannel returns a channel for receiving QR codes for authentication.
// On success it also kicks off the connection in a background goroutine, so
// callers just iterate the channel until pairing completes.
func (c *Client) GetQRChannel(ctx context.Context) (<-chan QRItem, error) {
	if c.IsLoggedIn() {
		return nil, fmt.Errorf("already logged in")
	}

	qrChan, err := c.wa.GetQRChannel(ctx)
	if err != nil {
		return nil, err
	}

	go func() {
		if err := c.Connect(); err != nil {
			c.log.Errorf("failed to connect: %v", err)
		}
	}()

	return qrChan, nil
}

// SendTextMessage sends a text message to a chat and persists it locally.
func (c *Client) SendTextMessage(ctx context.Context, chatJID string, text string) error {
	target, err := ParseJID(chatJID)
	if err != nil {
		return err
	}

	res, err := c.wa.SendText(ctx, target, TextSend{Body: text})
	if err != nil {
		return err
	}

	if err := c.msgRepo.SaveMessage(ctx, messaging.Message{
		ID:          res.ID,
		ChatJID:     chatJID,
		SenderJID:   res.Sender.String(),
		Text:        text,
		Timestamp:   res.Timestamp,
		IsFromMe:    true,
		MessageType: "text",
	}); err != nil {
		// Don't return the error — the send succeeded; local persistence is best-effort here.
		c.log.Warnf("Failed to persist sent message %s: %v", res.ID, err)
	}

	return nil
}

// RequestHistorySync requests additional message history from WhatsApp.
// If waitForSync is true, it blocks until the sync completes and returns the new messages.
//
// The caller coordination (historySyncChans) stays on the domain side — it's
// request/event matching, not whatsmeow API surface (per 03-CONTEXT Specifics).
func (c *Client) RequestHistorySync(ctx context.Context, chatJID string, count int, waitForSync bool) ([]messaging.MessageWithNames, error) {
	parsed, err := ParseJID(chatJID)
	if err != nil {
		return nil, fmt.Errorf("invalid chat JID: %w", err)
	}

	normalized := c.normalizeJID(ctx, parsed).String()

	oldestMessage, err := c.msgRepo.GetOldestMessage(c.ctx, normalized)
	if err != nil {
		return nil, fmt.Errorf("failed to get oldest message: %w", err)
	}
	if oldestMessage == nil {
		return nil, fmt.Errorf("no messages in database for this chat. Please wait for initial history sync")
	}

	last := LastKnownMessage{
		ID:        oldestMessage.ID,
		ChatJID:   parsed,
		IsFromMe:  oldestMessage.IsFromMe,
		Timestamp: oldestMessage.Timestamp,
	}

	if waitForSync {
		oldestTimestamp := oldestMessage.Timestamp
		syncChan := make(chan bool, 1)

		c.historySyncMux.Lock()
		c.historySyncChans[normalized] = syncChan
		c.historySyncMux.Unlock()

		if err := c.wa.RequestHistorySync(ctx, last, count); err != nil {
			c.historySyncMux.Lock()
			delete(c.historySyncChans, normalized)
			c.historySyncMux.Unlock()
			return nil, fmt.Errorf("failed to send history sync request: %w", err)
		}

		c.log.Infof("Sent ON_DEMAND history sync request for chat %s (count: %d)", normalized, count)

		select {
		case <-syncChan:
			c.log.Debugf("History sync completed for chat %s", normalized)
		case <-time.After(30 * time.Second):
			c.historySyncMux.Lock()
			delete(c.historySyncChans, normalized)
			c.historySyncMux.Unlock()
			return nil, fmt.Errorf("timeout waiting for history sync. Try using wait_for_sync=false for async mode")
		}

		messages, err := c.msgRepo.GetChatMessagesOlderThan(c.ctx, normalized, oldestTimestamp, count)
		if err != nil {
			return nil, fmt.Errorf("failed to retrieve newly loaded messages: %w", err)
		}
		c.log.Infof("Retrieved %d newly loaded messages for chat %s", len(messages), normalized)
		return messages, nil
	}

	// asynchronous mode
	if err := c.wa.RequestHistorySync(ctx, last, count); err != nil {
		return nil, fmt.Errorf("failed to send history sync request: %w", err)
	}
	c.log.Infof("Sent ON_DEMAND history sync request for chat %s (count: %d, async mode)", normalized, count)
	return []messaging.MessageWithNames{}, nil
}

// MyInfo contains the user's own WhatsApp profile information.
type MyInfo struct {
	JID          string // User's WhatsApp JID
	PushName     string // User's display name (from store)
	Status       string // User's bio/status message
	PictureID    string // Profile picture ID
	PictureURL   string // Profile picture download URL (empty if not set)
	BusinessName string // Verified business name (if applicable)
}

// GetMyInfo retrieves the current user's WhatsApp profile information,
// composing adapter calls: OwnJID + UserInfo + OwnPushName + LookupContact + ProfilePicture.
func (c *Client) GetMyInfo(ctx context.Context) (*MyInfo, error) {
	if !c.IsLoggedIn() {
		return nil, fmt.Errorf("not logged in")
	}

	myJID, err := c.wa.OwnJID(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get own JID: %w", err)
	}

	userInfoMap, err := c.wa.UserInfo(ctx, []JID{myJID})
	if err != nil {
		return nil, fmt.Errorf("failed to get user info: %w", err)
	}

	userInfo, ok := userInfoMap[myJID]
	if !ok {
		return nil, fmt.Errorf("user info not found for own JID")
	}

	pushName := c.wa.OwnPushName()

	var businessName string
	if contact, ok := c.wa.LookupContact(ctx, myJID); ok {
		businessName = contact.BusinessName
	}

	var pictureURL string
	pic, err := c.wa.ProfilePicture(ctx, myJID, false)
	if err == nil {
		pictureURL = pic.URL
	}
	// Ignore errors (ErrProfilePictureNotSet / ErrProfilePictureUnauthorized) — just leave URL empty.

	return &MyInfo{
		JID:          myJID.String(),
		PushName:     pushName,
		Status:       userInfo.Status,
		PictureID:    userInfo.PictureID,
		PictureURL:   pictureURL,
		BusinessName: businessName,
	}, nil
}

// ConnectionState returns the most recent connection-lifecycle kind observed
// by handleConnection (EVENT-04), along with the ban code and expiry set when
// Kind == "temp_banned" (EVENT-10). Callers (MCP surface) use this to expose
// connection degradation without subscribing to the webhook stream. The
// returned (banCode, banExpires) are zero values unless the last observed
// Kind was "temp_banned".
func (c *Client) ConnectionState() (kind string, banCode int, banExpires time.Time) {
	c.connMu.Lock()
	defer c.connMu.Unlock()
	return c.lastConnectionState, c.lastConnectionTempBan.Code, c.lastConnectionTempBan.Expires
}

// loadPendingMutationsTTL returns the TTL for orphan pending_mutations rows.
// Read from WAMCP_PENDING_MUTATIONS_TTL_HOURS (integer, >0); defaults to
// 30 days (720h) when unset or invalid (MSG-13 / D-02 default). Kept here
// — not in config.go — because this is client-wired runtime behaviour and
// the surrounding fields on Client are also lifecycle-owned.
func loadPendingMutationsTTL() time.Duration {
	const defaultTTL = 30 * 24 * time.Hour
	hours := config.GetEnvInt("WAMCP_PENDING_MUTATIONS_TTL_HOURS", 0)
	if hours <= 0 {
		return defaultTTL
	}
	return time.Duration(hours) * time.Hour
}

// loadPendingMutationsSweepInterval returns the period between background
// PurgeStalePendingMutations runs. Read from WAMCP_PENDING_MUTATIONS_SWEEP_HOURS
// (integer, >0); defaults to 24h. The sweep is disabled when the TTL is
// zero regardless of this value (see startPendingMutationsSweep).
func loadPendingMutationsSweepInterval() time.Duration {
	const defaultInterval = 24 * time.Hour
	hours := config.GetEnvInt("WAMCP_PENDING_MUTATIONS_SWEEP_HOURS", 0)
	if hours <= 0 {
		return defaultInterval
	}
	return time.Duration(hours) * time.Hour
}

// getEnabledTypes returns a list of enabled media types for logging.
func getEnabledTypes(types map[string]bool) []string {
	var enabled []string
	for t, v := range types {
		if v {
			enabled = append(enabled, t)
		}
	}
	return enabled
}
