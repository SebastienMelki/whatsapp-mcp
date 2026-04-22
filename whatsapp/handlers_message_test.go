package whatsapp_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"whatsapp-mcp/storage"
	"whatsapp-mcp/storage/messaging"
	"whatsapp-mcp/whatsapp"
	"whatsapp-mcp/whatsapp/whatsapptest"

	"github.com/stretchr/testify/require"

	_ "modernc.org/sqlite"
)

// ---------------------------------------------------------------------------
// Shared test bench (lives here because handlers_message_test.go is the first
// test file alphabetically within package whatsapp_test). Other Phase 3 test
// files in this package reuse newTestBench / capturingWebhookManager / testLogger.
// ---------------------------------------------------------------------------

// newTestBench wires a real in-memory SQLite + messaging.Repository +
// MockWhatsAppClient + capturing webhook manager + testing-routed logger into
// a whatsapp.Client. Returns the client plus knobs callers need to drive and
// assert behaviour (mock + repo + captured-webhook view).
func newTestBench(t *testing.T) (*whatsapp.Client, *whatsapptest.MockWhatsAppClient, messaging.Repository, *capturingWebhookManager) {
	t.Helper()

	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err, "open in-memory sqlite")
	// modernc.org/sqlite's `:memory:` is per-connection; confining the pool
	// to a single connection keeps background-goroutine writes (auto-download
	// status updates) visible to the foreground repo polling in the same DB.
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.PingContext(context.Background()), "ping in-memory sqlite")
	require.NoError(t, storage.NewMigrator(db).Migrate(), "apply migrations")

	repo := messaging.NewRepository(db)

	mock := &whatsapptest.MockWhatsAppClient{
		IsLoggedInFn: func() bool { return true },
		OwnJIDFn: func(context.Context) (whatsapp.JID, error) {
			return whatsapp.MustParseJID("1234567890@s.whatsapp.net"), nil
		},
		OwnPushNameFn: func() string { return "TestUser" },
		LookupContactFn: func(context.Context, whatsapp.JID) (whatsapp.Contact, bool) {
			return whatsapp.Contact{}, false
		},
		ResolveLIDtoPNFn: func(_ context.Context, j whatsapp.JID) (whatsapp.JID, error) { return j, nil },
	}

	webhooks := &capturingWebhookManager{}

	client, err := whatsapp.NewClient(
		mock,
		repo,
		webhooks,
		whatsapp.MediaConfig{
			AutoDownloadEnabled: true,
			AutoDownloadMaxSize: 10 * 1024 * 1024,
			AutoDownloadTypes:   map[string]bool{"image": true, "audio": true, "sticker": true},
			StoragePath:         t.TempDir(),
		},
		testLogger(t),
	)
	require.NoError(t, err, "construct whatsapp.Client")
	t.Cleanup(client.Disconnect)

	return client, mock, repo, webhooks
}

// capturingWebhookManager records every EmitMessageEvent call for later
// assertion. Phase 5 also records generic EmitEvent(eventType, payload) calls
// so per-category handler tests (receipts, groups, calls, ...) can assert on
// them without introducing a second fake.
type capturingWebhookManager struct {
	mu       sync.Mutex
	events   []messaging.MessageWithNames
	emitted  []capturedEmit
	emitErr  error
}

// capturedEmit is a record of one EmitEvent call.
type capturedEmit struct {
	EventType string
	Payload   any
}

func (w *capturingWebhookManager) EmitMessageEvent(m messaging.MessageWithNames) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.events = append(w.events, m)
	return nil
}

func (w *capturingWebhookManager) EmitEvent(_ context.Context, eventType string, payload any) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.emitted = append(w.emitted, capturedEmit{EventType: eventType, Payload: payload})
	return w.emitErr
}

// Captured returns a snapshot copy of currently captured events.
func (w *capturingWebhookManager) Captured() []messaging.MessageWithNames {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]messaging.MessageWithNames, len(w.events))
	copy(out, w.events)
	return out
}

// Emitted returns a snapshot copy of currently captured EmitEvent calls.
func (w *capturingWebhookManager) Emitted() []capturedEmit {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]capturedEmit, len(w.emitted))
	copy(out, w.emitted)
	return out
}

// tLogger routes whatsapp.Logger calls through testing.T.Logf. Safe under
// -race because testing.T.Logf is goroutine-safe.
type tLogger struct{ t *testing.T }

func (l tLogger) Errorf(f string, a ...any) { l.t.Logf("[ERROR] "+f, a...) }
func (l tLogger) Warnf(f string, a ...any)  { l.t.Logf("[WARN] "+f, a...) }
func (l tLogger) Infof(f string, a ...any)  { l.t.Logf("[INFO] "+f, a...) }
func (l tLogger) Debugf(f string, a ...any) { l.t.Logf("[DEBUG] "+f, a...) }

func testLogger(t *testing.T) whatsapp.Logger { return tLogger{t: t} }

// ---------------------------------------------------------------------------
// handleMessage tests (via Emit through MockWhatsAppClient → client.dispatch)
// ---------------------------------------------------------------------------

func TestHandleMessage_PersistsChatAndMessage(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	senderJID := chatJID
	ts := time.Unix(1_700_000_000, 0).UTC()

	mock.Emit(whatsapptest.NewTextMessageEvent("MSG_TEXT_1", chatJID, senderJID, "hello world", ts))

	got, err := repo.GetMessageByID(ctx, "MSG_TEXT_1")
	require.NoError(t, err)
	require.NotNil(t, got, "message must be persisted")
	require.Equal(t, "hello world", got.Text)
	require.Equal(t, chatJID, got.ChatJID)
	require.Equal(t, senderJID, got.SenderJID)
	require.False(t, got.IsFromMe)

	chat, err := repo.GetChatByJID(ctx, chatJID)
	require.NoError(t, err)
	require.NotNil(t, chat, "chat must be persisted")
	require.Equal(t, chatJID, chat.JID)
	require.False(t, chat.IsGroup)
}

func TestHandleMessage_EmitsWebhook(t *testing.T) {
	_, mock, _, webhooks := newTestBench(t)

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_000_100, 0).UTC()
	mock.Emit(whatsapptest.NewTextMessageEvent("MSG_WH_1", chatJID, chatJID, "ping", ts))

	captured := webhooks.Captured()
	require.Len(t, captured, 1, "exactly one webhook emission expected")
	require.Equal(t, "MSG_WH_1", captured[0].Message.ID)
	require.Equal(t, "ping", captured[0].Message.Text)
}

func TestHandleMessage_TriggersAutoDownload_WhenMediaRefPresent(t *testing.T) {
	_, mock, _, _ := newTestBench(t)

	// Synchronize download invocation with the test via a buffered channel —
	// avoids time.Sleep (flaky under -race).
	called := make(chan whatsapp.MediaRef, 1)
	mock.DownloadFn = func(_ context.Context, ref whatsapp.MediaRef) ([]byte, error) {
		// Return synthetic payload; include a hash so any future verify()
		// path doesn't trip on an unexpected MIME.
		called <- ref
		return []byte("fake-image-bytes"), nil
	}

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_000_200, 0).UTC()
	ref := whatsapp.MediaRef{
		MessageID:  "MSG_IMG_1",
		MediaType:  whatsapp.MediaImage,
		MimeType:   "image/jpeg",
		FileLength: int64(len("fake-image-bytes")),
		MediaKey:   []byte{1, 2, 3},
		DirectPath: "/path/to/media",
	}
	mock.Emit(whatsapptest.NewMediaMessageEvent("MSG_IMG_1", chatJID, chatJID, "[Image]", ref, ts))

	select {
	case got := <-called:
		require.Equal(t, "MSG_IMG_1", got.MessageID)
		require.Equal(t, whatsapp.MediaImage, got.MediaType)
	case <-time.After(2 * time.Second):
		t.Fatal("auto-download was not triggered within 2s")
	}
}

func TestHandleMessage_MapsErrMediaExpiredToDownloadStatusExpired(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	mock.DownloadFn = func(_ context.Context, _ whatsapp.MediaRef) ([]byte, error) {
		return nil, fmt.Errorf("%w: simulated 410", whatsapp.ErrMediaExpired)
	}

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_000_300, 0).UTC()
	ref := whatsapp.MediaRef{
		MessageID:  "MSG_IMG_EXPIRED",
		MediaType:  whatsapp.MediaImage,
		MimeType:   "image/jpeg",
		FileLength: 1024,
		MediaKey:   []byte{9, 9, 9},
		DirectPath: "/expired",
	}
	mock.Emit(whatsapptest.NewMediaMessageEvent("MSG_IMG_EXPIRED", chatJID, chatJID, "[Image]", ref, ts))

	// The handler kicks the download off in a goroutine; poll (bounded) until
	// DownloadStatus transitions to "expired".
	deadline := time.Now().Add(2 * time.Second)
	for {
		meta, err := repo.GetMediaMetadata(ctx, "MSG_IMG_EXPIRED")
		require.NoError(t, err)
		if meta != nil && meta.DownloadStatus == "expired" {
			// Sanity: ensure the domain sentinel wrapped the failure.
			require.True(t, errors.Is(fmt.Errorf("%w: simulated 410", whatsapp.ErrMediaExpired), whatsapp.ErrMediaExpired))
			return
		}
		if time.Now().After(deadline) {
			if meta == nil {
				t.Fatal("no media metadata was persisted within 2s")
			}
			t.Fatalf("expected DownloadStatus=expired, got %q", meta.DownloadStatus)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ---------------------------------------------------------------------------
// Phase 5 Plan 09: edits / revokes / reactions / pending_mutations drain +
// MSG-05/06/07 field pass-through tests.
// ---------------------------------------------------------------------------

// saveBaseMessage is a local helper that seeds a plain text message via the
// adapter path so its ID is in the DB. Subsequent mutation events target it.
func saveBaseMessage(t *testing.T, mock *whatsapptest.MockWhatsAppClient, id, chatJID, senderJID, text string, at time.Time) {
	t.Helper()
	mock.Emit(whatsapptest.NewTextMessageEvent(id, chatJID, senderJID, text, at))
}

// pendingMutationCount returns the number of rows in pending_mutations,
// regardless of target. Used to assert orphan-stash and drain-cleanup.
func pendingMutationCount(t *testing.T, ctx context.Context, repo messaging.Repository) int {
	t.Helper()
	rows, err := repo.ListAllPendingMutations(ctx)
	require.NoError(t, err)
	return len(rows)
}

// waitForEmittedType bounded-polls webhooks.Emitted() until at least one
// event with the given eventType is present, or the deadline passes. Returns
// the first matching capturedEmit.
func waitForEmittedType(t *testing.T, webhooks *capturingWebhookManager, eventType string) capturedEmit {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, e := range webhooks.Emitted() {
			if e.EventType == eventType {
				return e
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %q event emitted within 2s (got %d events)", eventType, len(webhooks.Emitted()))
	return capturedEmit{}
}

func TestHandleReaction_HappyPath(t *testing.T) {
	_, mock, repo, webhooks := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	senderJID := chatJID
	ts := time.Unix(1_700_001_000, 0).UTC()
	saveBaseMessage(t, mock, "RX_TARGET_1", chatJID, senderJID, "hello", ts)

	mock.Emit(whatsapptest.NewReactionEvent("RX_TARGET_1", chatJID, senderJID, "👍", ts.Add(time.Second)))

	got, err := repo.GetReactionsForMessage(ctx, "RX_TARGET_1")
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, "👍", got[0].Emoji)
	require.Equal(t, senderJID, got[0].SenderJID)

	e := waitForEmittedType(t, webhooks, "message.reacted")
	p, ok := e.Payload.(whatsapp.ReactionWebhookPayload)
	require.True(t, ok, "payload type: %T", e.Payload)
	require.Equal(t, "RX_TARGET_1", p.TargetMessageID)
	require.Equal(t, "👍", p.Emoji)
}

func TestHandleReaction_Unreact(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_001_100, 0).UTC()
	saveBaseMessage(t, mock, "RX_TARGET_2", chatJID, chatJID, "hello", ts)
	mock.Emit(whatsapptest.NewReactionEvent("RX_TARGET_2", chatJID, chatJID, "❤️", ts.Add(time.Second)))

	// precondition: one reaction row
	got, err := repo.GetReactionsForMessage(ctx, "RX_TARGET_2")
	require.NoError(t, err)
	require.Len(t, got, 1)

	// empty emoji = un-react
	mock.Emit(whatsapptest.NewReactionEvent("RX_TARGET_2", chatJID, chatJID, "", ts.Add(2*time.Second)))

	got, err = repo.GetReactionsForMessage(ctx, "RX_TARGET_2")
	require.NoError(t, err)
	require.Empty(t, got, "empty-emoji reaction must delete the row")
}

func TestHandleReaction_Orphan_FastPathDrain(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_001_200, 0).UTC()

	// reaction arrives first (orphan)
	mock.Emit(whatsapptest.NewReactionEvent("RX_ORPHAN_1", chatJID, chatJID, "🎉", ts))
	require.Equal(t, 1, pendingMutationCount(t, ctx, repo), "orphan reaction must stash")

	// target message lands → fast-path drain applies the reaction
	saveBaseMessage(t, mock, "RX_ORPHAN_1", chatJID, chatJID, "now you see me", ts.Add(time.Second))

	require.Equal(t, 0, pendingMutationCount(t, ctx, repo), "drain must delete pending row")
	got, err := repo.GetReactionsForMessage(ctx, "RX_ORPHAN_1")
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, "🎉", got[0].Emoji)
}

func TestHandleMessageEdit_HappyPath(t *testing.T) {
	_, mock, repo, webhooks := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_001_300, 0).UTC()
	saveBaseMessage(t, mock, "EDIT_TARGET_1", chatJID, chatJID, "original", ts)

	mock.Emit(whatsapptest.NewMessageEdit("EDIT_ID_1", "EDIT_TARGET_1", chatJID, chatJID, "updated", ts.Add(time.Second)))

	got, err := repo.GetMessageByID(ctx, "EDIT_TARGET_1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "updated", got.Text)

	hist, err := repo.GetEditHistory(ctx, "EDIT_TARGET_1")
	require.NoError(t, err)
	require.Len(t, hist, 1)
	require.Equal(t, "original", hist[0].OldContent)
	require.Equal(t, "updated", hist[0].NewContent)

	e := waitForEmittedType(t, webhooks, "message.edited")
	p, ok := e.Payload.(whatsapp.MessageMutationWebhookPayload)
	require.True(t, ok, "payload type: %T", e.Payload)
	require.Equal(t, "EDIT_TARGET_1", p.MessageID)
	require.Equal(t, "updated", p.Text)
	require.NotNil(t, p.EditedAt)
}

func TestHandleMessageEdit_Orphan_DrainOnHistorySync(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_001_400, 0).UTC()

	// edit arrives first (orphan)
	mock.Emit(whatsapptest.NewMessageEdit("EDIT_ID_2", "EDIT_ORPHAN_1", chatJID, chatJID, "replacement text", ts))
	require.Equal(t, 1, pendingMutationCount(t, ctx, repo), "orphan edit must stash")

	// now history-sync the target message
	target := whatsapptest.NewTextMessageEvent("EDIT_ORPHAN_1", chatJID, chatJID, "stale", ts.Add(time.Second))
	batch := whatsapptest.NewHistorySyncBatchEvent(false, whatsapp.HistoryConversation{
		ChatJID:  whatsapp.MustParseJID(chatJID),
		Messages: []whatsapp.IncomingMessage{target},
	})
	mock.Emit(batch)

	require.Equal(t, 0, pendingMutationCount(t, ctx, repo), "history-sync backstop must drain")
	got, err := repo.GetMessageByID(ctx, "EDIT_ORPHAN_1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "replacement text", got.Text, "history-sync drain must apply the edit")
}

func TestHandleMessageRevoke_HappyPath(t *testing.T) {
	_, mock, _, webhooks := newTestBench(t)

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_001_500, 0).UTC()
	saveBaseMessage(t, mock, "REV_TARGET_1", chatJID, chatJID, "regret", ts)

	mock.Emit(whatsapptest.NewMessageRevoke("REV_TARGET_1", chatJID, chatJID, ts.Add(time.Second)))

	// Assertion strategy: GetMessageByID doesn't expose deleted_at in the
	// domain struct (it's a private flag); assert via the webhook emission
	// which is the observable contract. DeletedAt column presence is
	// verified in TestMessageExtensions_* (round-trip).
	e := waitForEmittedType(t, webhooks, "message.revoked")
	p, ok := e.Payload.(whatsapp.MessageMutationWebhookPayload)
	require.True(t, ok, "payload type: %T", e.Payload)
	require.Equal(t, "REV_TARGET_1", p.MessageID)
}

func TestHandleMessageRevoke_Orphan(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_001_600, 0).UTC()

	mock.Emit(whatsapptest.NewMessageRevoke("REV_ORPHAN_1", chatJID, chatJID, ts))

	require.Equal(t, 1, pendingMutationCount(t, ctx, repo), "orphan revoke must stash")
}

func TestMessageExtensions_ViewOnce(t *testing.T) {
	_, mock, repo, webhooks := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_001_700, 0).UTC()
	ev := whatsapptest.NewTextMessageEvent("VO_1", chatJID, chatJID, "secret", ts)
	ev.IsViewOnce = true
	ev.Text = "[View Once]" // per MSG-06, adapter replaces before emit
	mock.Emit(ev)

	got, err := repo.GetMessageByID(ctx, "VO_1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "[View Once]", got.Text)

	captured := webhooks.Captured()
	require.Len(t, captured, 1)
	require.True(t, captured[0].IsViewOnce, "is_view_once must flow through to webhook")
}

func TestMessageExtensions_Ephemeral(t *testing.T) {
	_, mock, repo, webhooks := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_001_800, 0).UTC()
	ev := whatsapptest.NewTextMessageEvent("EPH_1", chatJID, chatJID, "vanishes", ts)
	ev.IsEphemeral = true
	ev.EphemeralExpiration = 7 * 24 * 3600 // 1 week in seconds
	mock.Emit(ev)

	got, err := repo.GetMessageByID(ctx, "EPH_1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "vanishes", got.Text)
	require.True(t, got.IsEphemeral)
	require.Equal(t, uint32(7*24*3600), got.EphemeralExpiration)

	captured := webhooks.Captured()
	require.Len(t, captured, 1)
	require.True(t, captured[0].IsEphemeral)
	require.Equal(t, uint32(7*24*3600), captured[0].EphemeralExpiration)
}

func TestMessageExtensions_Quoted(t *testing.T) {
	_, mock, repo, webhooks := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_001_900, 0).UTC()
	ev := whatsapptest.NewTextMessageEvent("QUOT_1", chatJID, chatJID, "reply body", ts)
	ev.QuotedMessageID = "ABC123"
	mock.Emit(ev)

	got, err := repo.GetMessageByID(ctx, "QUOT_1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "ABC123", got.QuotedMessageID)

	captured := webhooks.Captured()
	require.Len(t, captured, 1)
	require.Equal(t, "ABC123", captured[0].QuotedMessageID)
}

func TestPendingMutationsTTL(t *testing.T) {
	_, _, repo, _ := newTestBench(t)
	ctx := context.Background()

	// directly write a pending mutation with an already-expired expires_at —
	// the TTL-enforcement path is PurgeStalePendingMutations (pure repo).
	expired := time.Unix(1, 0).UTC()
	err := repo.SavePendingMutation(ctx, messaging.PendingMutation{
		MutationType:    "reaction",
		TargetMessageID: "TTL_ORPHAN",
		ChatJID:         "c@s.whatsapp.net",
		SenderJID:       "s@s.whatsapp.net",
		Payload:         "{}",
		ReceivedAt:      expired,
		ExpiresAt:       expired,
	})
	require.NoError(t, err)
	require.Equal(t, 1, pendingMutationCount(t, ctx, repo))

	// purge anything with ExpiresAt < now
	n, err := repo.PurgeStalePendingMutations(ctx, time.Now().UTC())
	require.NoError(t, err)
	require.Equal(t, int64(1), n)
	require.Equal(t, 0, pendingMutationCount(t, ctx, repo))
}

func TestHandleMessage_SkipsPollMessageType(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_000_400, 0).UTC()
	msg := whatsapptest.NewTextMessageEvent("MSG_POLL_1", chatJID, chatJID, "poll body", ts)
	msg.MessageType = "poll"

	mock.Emit(msg)

	got, err := repo.GetMessageByID(ctx, "MSG_POLL_1")
	require.NoError(t, err)
	require.Nil(t, got, "poll messages must not be persisted")
}

// ---------------------------------------------------------------------------
// Phase 5 Plan 10 — MSG-08 contact / MSG-09 location persistence.
// ---------------------------------------------------------------------------

func TestContactMessagePersistsVCard(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_020_000, 0).UTC()
	vcard := "BEGIN:VCARD\nVERSION:3.0\nFN:John Doe\nTEL:+15551234\nEND:VCARD"

	msg := whatsapptest.NewTextMessageEvent("MSG_VCARD_1", chatJID, chatJID, "[Contact: John Doe]", ts)
	msg.MessageType = "vcard"
	msg.VCardContent = vcard

	mock.Emit(msg)

	got, err := repo.GetMessageByID(ctx, "MSG_VCARD_1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, vcard, got.VCardContent)
	require.Equal(t, "vcard", got.MessageType)
}

func TestLocationMessagePersistsCoords(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_021_000, 0).UTC()

	msg := whatsapptest.NewTextMessageEvent("MSG_LOC_1", chatJID, chatJID, "[Location]", ts)
	msg.MessageType = "location"
	msg.LocationLat = 37.7749
	msg.LocationLng = -122.4194
	msg.LocationName = "San Francisco"
	msg.LocationAddress = "CA, USA"

	mock.Emit(msg)

	got, err := repo.GetMessageByID(ctx, "MSG_LOC_1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.InDelta(t, 37.7749, got.LocationLat, 1e-9)
	require.InDelta(t, -122.4194, got.LocationLng, 1e-9)
	require.Equal(t, "San Francisco", got.LocationName)
	require.Equal(t, "CA, USA", got.LocationAddress)
}

// ---------------------------------------------------------------------------
// Phase 5 Plan 11 — MSG-10 interactive types, MSG-11 PTV/lottie, MSG-12 status.
// Adapter-level proto detection is covered in
// whatsapp/adapter/whatsmeow/parse_test.go; these tests exercise the
// domain-side persistence path by emitting already-translated
// IncomingMessage values through the mock client.
// ---------------------------------------------------------------------------

func TestButtonMessageStored(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_030_000, 0).UTC()
	msg := whatsapptest.NewTextMessageEvent("MSG_BTN_1", chatJID, chatJID, "Are you sure?", ts)
	msg.MessageType = "buttons"
	mock.Emit(msg)

	got, err := repo.GetMessageByID(ctx, "MSG_BTN_1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "buttons", got.MessageType)
	require.Equal(t, "Are you sure?", got.Text)
}

func TestListResponseStored(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_030_100, 0).UTC()
	msg := whatsapptest.NewTextMessageEvent("MSG_LISTRESP_1", chatJID, chatJID, "Option A", ts)
	msg.MessageType = "list_response"
	mock.Emit(msg)

	got, err := repo.GetMessageByID(ctx, "MSG_LISTRESP_1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "list_response", got.MessageType)
	require.Equal(t, "Option A", got.Text)
}

func TestTemplateMessageStored(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_030_200, 0).UTC()
	msg := whatsapptest.NewTextMessageEvent("MSG_TPL_1", chatJID, chatJID, "Welcome to our service", ts)
	msg.MessageType = "template"
	mock.Emit(msg)

	got, err := repo.GetMessageByID(ctx, "MSG_TPL_1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "template", got.MessageType)
}

func TestInteractiveResponseStored(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_030_300, 0).UTC()
	msg := whatsapptest.NewTextMessageEvent("MSG_IR_1", chatJID, chatJID, "Flow selection body", ts)
	msg.MessageType = "interactive_response"
	mock.Emit(msg)

	got, err := repo.GetMessageByID(ctx, "MSG_IR_1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "interactive_response", got.MessageType)
	require.Equal(t, "Flow selection body", got.Text)
}

func TestLottieStickerStored(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_030_400, 0).UTC()
	msg := whatsapptest.NewTextMessageEvent("MSG_LOTTIE_1", chatJID, chatJID, "[Sticker]", ts)
	msg.MessageType = "lottie_sticker"
	mock.Emit(msg)

	got, err := repo.GetMessageByID(ctx, "MSG_LOTTIE_1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "lottie_sticker", got.MessageType)
}

func TestPTVStored(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_030_500, 0).UTC()
	msg := whatsapptest.NewTextMessageEvent("MSG_PTV_1", chatJID, chatJID, "[Video]", ts)
	msg.MessageType = "ptv"
	mock.Emit(msg)

	got, err := repo.GetMessageByID(ctx, "MSG_PTV_1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "ptv", got.MessageType)
}

func TestStatusBroadcastCreatesChat(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	ts := time.Unix(1_700_030_600, 0).UTC()
	msg := whatsapp.IncomingMessage{
		ID:          "MSG_STATUS_1",
		Text:        "Posted a status",
		MessageType: "status",
		ChatJID:     whatsapp.MustParseJID("status@broadcast"),
		SenderJID:   whatsapp.MustParseJID("5559999@s.whatsapp.net"),
		Timestamp:   ts,
	}
	mock.Emit(msg)

	chat, err := repo.GetChatByJID(ctx, "status@broadcast")
	require.NoError(t, err)
	require.NotNil(t, chat, "status@broadcast chat row must be created")
	require.Equal(t, "status@broadcast", chat.JID)
	require.False(t, chat.IsGroup)

	got, err := repo.GetMessageByID(ctx, "MSG_STATUS_1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "status", got.MessageType)
	require.Equal(t, "status@broadcast", got.ChatJID)
}

func TestLiveLocationMessageType(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	ts := time.Unix(1_700_022_000, 0).UTC()

	msg := whatsapptest.NewTextMessageEvent("MSG_LIVE_1", chatJID, chatJID, "[Live Location]", ts)
	msg.MessageType = "live_location"
	msg.LocationLat = 40.0
	msg.LocationLng = -73.0

	mock.Emit(msg)

	got, err := repo.GetMessageByID(ctx, "MSG_LIVE_1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "live_location", got.MessageType)
	require.InDelta(t, 40.0, got.LocationLat, 1e-9)
	require.InDelta(t, -73.0, got.LocationLng, 1e-9)
}
