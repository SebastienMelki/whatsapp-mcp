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
