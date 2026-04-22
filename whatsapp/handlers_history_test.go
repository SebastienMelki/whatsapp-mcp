package whatsapp_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"whatsapp-mcp/storage/messaging"
	"whatsapp-mcp/whatsapp"
	"whatsapp-mcp/whatsapp/whatsapptest"

	"github.com/stretchr/testify/require"
)

// TestHistoryDownloadPool_RespectsPoolSize verifies D-17 (bounded worker
// pool). Preserved from the original internal-package test; accesses
// downloadWithPool via the test-only re-export in export_test.go so this
// file can stay in package whatsapp_test alongside the handler tests.
//
// Nyquist: asserts the invariant directly via atomic high-water mark, so the
// race detector also observes shared-memory semantics on the semaphore.
func TestHistoryDownloadPool_RespectsPoolSize(t *testing.T) {
	const (
		numDownloads = 100
		workers      = 5
	)

	var (
		active    atomic.Int32
		maxActive atomic.Int32
		callCount atomic.Int32
	)

	fakeDownload := func(ctx context.Context, _ *messaging.MediaMetadata) error {
		callCount.Add(1)
		n := active.Add(1)
		defer active.Add(-1)

		// Update the high-water mark via compare-and-swap.
		for {
			cur := maxActive.Load()
			if n <= cur {
				break
			}
			if maxActive.CompareAndSwap(cur, n) {
				break
			}
		}

		select {
		case <-time.After(50 * time.Millisecond):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	downloads := make([]*messaging.MediaMetadata, numDownloads)
	for i := 0; i < numDownloads; i++ {
		downloads[i] = &messaging.MediaMetadata{
			MessageID: fmt.Sprintf("test-msg-%d", i),
		}
	}

	succeeded, failed := whatsapp.DownloadWithPool(context.Background(), downloads, workers, fakeDownload)

	require.Equal(t, int32(numDownloads), callCount.Load(),
		"every download invoked exactly once")
	require.Equal(t, numDownloads, succeeded, "all fake downloads should succeed")
	require.Equal(t, 0, failed, "no fake downloads should fail")

	require.LessOrEqual(t, maxActive.Load(), int32(workers),
		"concurrency exceeded pool size: %d > %d", maxActive.Load(), workers)
}

// ---------------------------------------------------------------------------
// handleHistorySync tests — drive via Emit(HistorySyncBatch)
// ---------------------------------------------------------------------------

func TestHandleHistorySync_BulkSavesMessagesAndChats(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chat1 := whatsapp.MustParseJID("1111@s.whatsapp.net")
	chat2 := whatsapp.MustParseJID("2222@s.whatsapp.net")
	ts := time.Unix(1_700_100_000, 0).UTC()

	mkMsg := func(id string, chat whatsapp.JID, offset int) whatsapp.IncomingMessage {
		return whatsapp.IncomingMessage{
			ID:          id,
			ChatJID:     chat,
			SenderJID:   chat,
			Text:        "msg " + id,
			MessageType: "text",
			Timestamp:   ts.Add(time.Duration(offset) * time.Second),
		}
	}

	batch := whatsapptest.NewHistorySyncBatchEvent(false,
		whatsapp.HistoryConversation{
			ChatJID: chat1,
			Messages: []whatsapp.IncomingMessage{
				mkMsg("H1_A", chat1, 0),
				mkMsg("H1_B", chat1, 1),
				mkMsg("H1_C", chat1, 2),
			},
		},
		whatsapp.HistoryConversation{
			ChatJID: chat2,
			Messages: []whatsapp.IncomingMessage{
				mkMsg("H2_A", chat2, 0),
				mkMsg("H2_B", chat2, 1),
				mkMsg("H2_C", chat2, 2),
			},
		},
	)

	mock.Emit(batch)

	for _, id := range []string{"H1_A", "H1_B", "H1_C", "H2_A", "H2_B", "H2_C"} {
		got, err := repo.GetMessageByID(ctx, id)
		require.NoError(t, err)
		require.NotNil(t, got, "message %s must be persisted", id)
		require.Equal(t, "msg "+id, got.Text)
	}

	for _, jid := range []string{chat1.String(), chat2.String()} {
		chat, err := repo.GetChatByJID(ctx, jid)
		require.NoError(t, err)
		require.NotNil(t, chat, "chat %s must be persisted", jid)
	}

	// Also verify GetChatMessages returns the expected count per chat.
	for _, c := range []whatsapp.JID{chat1, chat2} {
		msgs, err := repo.GetChatMessages(ctx, c.String(), 10, 0)
		require.NoError(t, err)
		require.Len(t, msgs, 3, "chat %s should have 3 messages", c)
	}
}

func TestHandleHistorySync_SavesPushNames(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	batch := whatsapp.HistorySyncBatch{
		IsOnDemand: false,
		PushNames: map[string]string{
			"1111@s.whatsapp.net": "Alice",
			"2222@s.whatsapp.net": "Bob",
		},
	}

	mock.Emit(batch)

	alice, err := repo.GetPushName(ctx, "1111@s.whatsapp.net")
	require.NoError(t, err)
	require.Equal(t, "Alice", alice)

	bob, err := repo.GetPushName(ctx, "2222@s.whatsapp.net")
	require.NoError(t, err)
	require.Equal(t, "Bob", bob)
}

func TestHandleHistorySync_OnDemand_SignalsWaitingCaller(t *testing.T) {
	client, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chatJID := whatsapp.MustParseJID("5551234@s.whatsapp.net")
	chatJIDStr := chatJID.String()

	// Seed an oldest message so RequestHistorySync's pre-check passes.
	ts := time.Unix(1_700_200_000, 0).UTC()
	require.NoError(t, repo.SaveChat(ctx, messaging.Chat{
		JID:             chatJIDStr,
		LastMessageTime: ts,
	}))
	require.NoError(t, repo.SaveMessage(ctx, messaging.Message{
		ID:          "SEED_1",
		ChatJID:     chatJIDStr,
		SenderJID:   chatJIDStr,
		Text:        "seed",
		Timestamp:   ts,
		MessageType: "text",
	}))

	// The adapter call becomes a no-op — we drive the completion event from
	// the test via Emit below. But we need the caller goroutine to register
	// its syncChan entry *before* we Emit. Use a channel that the mock
	// RequestHistorySyncFn signals once it's invoked (guaranteed to be after
	// the syncChan registration, since both happen in RequestHistorySync).
	registered := make(chan struct{}, 1)
	mock.RequestHistorySyncFn = func(_ context.Context, _ whatsapp.LastKnownMessage, _ int) error {
		registered <- struct{}{}
		return nil
	}

	done := make(chan error, 1)
	go func() {
		_, err := client.RequestHistorySync(ctx, chatJIDStr, 50, true /* waitForSync */)
		done <- err
	}()

	// Wait for the caller goroutine to register its sync channel.
	select {
	case <-registered:
	case <-time.After(2 * time.Second):
		t.Fatal("RequestHistorySync was not invoked within 2s")
	}

	// Emit a completion batch for this chat.
	mock.Emit(whatsapptest.NewHistorySyncBatchEvent(true,
		whatsapp.HistoryConversation{ChatJID: chatJID, Messages: []whatsapp.IncomingMessage{}},
	))

	select {
	case err := <-done:
		// No new messages fetched; caller may get either nil or a benign "no
		// new messages" error depending on the repo timestamp semantics. We
		// just require the goroutine returns (i.e. was signalled, not
		// blocked on its syncChan).
		_ = err
	case <-time.After(5 * time.Second):
		t.Fatal("RequestHistorySync did not return after matching HistorySyncBatch")
	}
}
