package whatsapp_test

import (
	"context"
	"testing"
	"time"

	"whatsapp-mcp/storage/messaging"
	"whatsapp-mcp/whatsapp"

	"github.com/stretchr/testify/require"
)

// TestSendTextMessage_PersistsLocally verifies the orchestration boundary:
// client.SendTextMessage delegates to adapter.SendText and, on success,
// persists the sent message locally via msgRepo.SaveMessage (IsFromMe=true).
func TestSendTextMessage_PersistsLocally(t *testing.T) {
	client, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	ownJID := whatsapp.MustParseJID("1234567890@s.whatsapp.net")
	sentAt := time.Unix(1_700_400_000, 0).UTC()
	mock.SendTextFn = func(_ context.Context, _ whatsapp.JID, _ whatsapp.TextSend) (whatsapp.SendResult, error) {
		return whatsapp.SendResult{
			ID:        "MSG_SENT_1",
			Sender:    ownJID,
			Timestamp: sentAt,
		}, nil
	}

	require.NoError(t, client.SendTextMessage(ctx, "peer@s.whatsapp.net", "hello"))

	msg, err := repo.GetMessageByID(ctx, "MSG_SENT_1")
	require.NoError(t, err)
	require.NotNil(t, msg, "sent message must be persisted")
	require.Equal(t, "hello", msg.Text)
	require.True(t, msg.IsFromMe)
	require.Equal(t, "peer@s.whatsapp.net", msg.ChatJID)
	require.Equal(t, ownJID.String(), msg.SenderJID)
}

// TestRequestHistorySync_DelegatesToAdapter verifies that RequestHistorySync
// (async mode) threads the caller's chat JID + count through to the adapter's
// RequestHistorySync and returns without blocking.
func TestRequestHistorySync_DelegatesToAdapter(t *testing.T) {
	client, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551@s.whatsapp.net"
	ts := time.Unix(1_700_500_000, 0).UTC()

	// Seed an oldest message so the pre-check passes.
	require.NoError(t, repo.SaveChat(ctx, messaging.Chat{JID: chatJID, LastMessageTime: ts}))
	require.NoError(t, repo.SaveMessage(ctx, messaging.Message{
		ID:          "SEED",
		ChatJID:     chatJID,
		SenderJID:   chatJID,
		Text:        "seed",
		Timestamp:   ts,
		MessageType: "text",
	}))

	var (
		gotLast  whatsapp.LastKnownMessage
		gotCount int
		called   int
	)
	mock.RequestHistorySyncFn = func(_ context.Context, last whatsapp.LastKnownMessage, count int) error {
		gotLast = last
		gotCount = count
		called++
		return nil
	}

	msgs, err := client.RequestHistorySync(ctx, chatJID, 50, false /* waitForSync */)
	require.NoError(t, err)
	require.Empty(t, msgs, "async mode returns empty slice immediately")

	require.Equal(t, 1, called, "adapter.RequestHistorySync must be invoked exactly once")
	require.Equal(t, 50, gotCount)
	require.Equal(t, chatJID, gotLast.ChatJID.String())
	require.Equal(t, "SEED", gotLast.ID)
	require.False(t, gotLast.IsFromMe)
	require.Equal(t, ts.Unix(), gotLast.Timestamp.Unix())
}

// TestGetMyInfo_ComposesAdapterCalls verifies the orchestration: GetMyInfo
// composes OwnJID + UserInfo + OwnPushName + LookupContact + ProfilePicture
// into a single MyInfo with all fields populated correctly.
func TestGetMyInfo_ComposesAdapterCalls(t *testing.T) {
	client, mock, _, _ := newTestBench(t)
	ctx := context.Background()

	ownJID := whatsapp.MustParseJID("1234567890@s.whatsapp.net")

	mock.OwnJIDFn = func(context.Context) (whatsapp.JID, error) { return ownJID, nil }
	mock.OwnPushNameFn = func() string { return "Me" }
	mock.UserInfoFn = func(_ context.Context, _ []whatsapp.JID) (map[whatsapp.JID]whatsapp.UserInfo, error) {
		return map[whatsapp.JID]whatsapp.UserInfo{
			ownJID: {Status: "online", PictureID: "pic1"},
		}, nil
	}
	mock.LookupContactFn = func(context.Context, whatsapp.JID) (whatsapp.Contact, bool) {
		return whatsapp.Contact{
			Found:        true,
			FullName:     "My Full Name",
			FirstName:    "My",
			BusinessName: "My Biz",
		}, true
	}
	mock.ProfilePictureFn = func(context.Context, whatsapp.JID, bool) (whatsapp.ProfilePicture, error) {
		return whatsapp.ProfilePicture{URL: "https://pic.example/1.jpg", ID: "pic1"}, nil
	}

	info, err := client.GetMyInfo(ctx)
	require.NoError(t, err)
	require.NotNil(t, info)
	require.Equal(t, ownJID.String(), info.JID)
	require.Equal(t, "Me", info.PushName)
	require.Equal(t, "online", info.Status)
	require.Equal(t, "pic1", info.PictureID)
	require.Equal(t, "https://pic.example/1.jpg", info.PictureURL)
	require.Equal(t, "My Biz", info.BusinessName)
}
