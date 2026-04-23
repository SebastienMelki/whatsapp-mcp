package messaging_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"whatsapp-mcp/storage/messaging"
	"whatsapp-mcp/storage/storetest"
)

// newTestRepo returns a messaging.Repository backed by storetest.NewTestDB
// (in-memory SQLite with migrations applied). Per CLAUDE.md §Testing: real
// in-memory SQLite — never mocked.
func newTestRepo(t *testing.T) messaging.Repository {
	t.Helper()
	return messaging.NewRepository(storetest.NewTestDB(t))
}

// seedChat inserts a chat required by FK constraints before inserting messages.
func seedChat(t *testing.T, ctx context.Context, repo messaging.Repository, jid string) {
	t.Helper()
	require.NoError(t, repo.SaveChat(ctx, messaging.Chat{
		JID:             jid,
		PushName:        "Test Chat",
		LastMessageTime: time.Unix(1700000000, 0),
	}))
}

// seedMessage creates a message with a unique ID in the given chat.
func seedMessage(t *testing.T, ctx context.Context, repo messaging.Repository, id, chatJID, senderJID string, ts int64) messaging.Message {
	t.Helper()
	msg := messaging.Message{
		ID:          id,
		ChatJID:     chatJID,
		SenderJID:   senderJID,
		Text:        "hello " + id,
		Timestamp:   time.Unix(ts, 0),
		IsFromMe:    false,
		MessageType: "text",
	}
	require.NoError(t, repo.SaveMessage(ctx, msg))
	return msg
}

func TestRepository_MigrationsApplyOnEmptyMemoryDB(t *testing.T) {
	repo := newTestRepo(t)
	require.NotNil(t, repo)
}

func TestRepository_SaveMessage_RoundTrip(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	// must seed the chat first (FK constraint)
	seedChat(t, ctx, repo, "123@s.whatsapp.net")

	msg := messaging.Message{
		ID:          "msg-abc",
		ChatJID:     "123@s.whatsapp.net",
		SenderJID:   "456@s.whatsapp.net",
		Text:        "hello",
		Timestamp:   time.Unix(1700000000, 0),
		IsFromMe:    false,
		MessageType: "text",
	}
	require.NoError(t, repo.SaveMessage(ctx, msg))

	got, err := repo.GetMessageByID(ctx, msg.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, msg.ID, got.ID)
	assert.Equal(t, msg.Text, got.Text)
	assert.Equal(t, msg.Timestamp.Unix(), got.Timestamp.Unix())
	assert.Equal(t, msg.IsFromMe, got.IsFromMe)
	assert.Equal(t, msg.MessageType, got.MessageType)
	assert.Equal(t, msg.ChatJID, got.ChatJID)
	assert.Equal(t, msg.SenderJID, got.SenderJID)
}

func TestRepository_GetMessageByID_ReturnsNilWhenNotFound(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	got, err := repo.GetMessageByID(ctx, "nonexistent-id")
	require.NoError(t, err)
	assert.Nil(t, got)
}

func TestRepository_GetOldestMessage_OrdersByTimestampAsc(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chatJID := "chat-1@s.whatsapp.net"
	seedChat(t, ctx, repo, chatJID)

	seedMessage(t, ctx, repo, "msg-1", chatJID, "sender@s.whatsapp.net", 1700000200)
	seedMessage(t, ctx, repo, "msg-2", chatJID, "sender@s.whatsapp.net", 1700000100) // oldest
	seedMessage(t, ctx, repo, "msg-3", chatJID, "sender@s.whatsapp.net", 1700000300)

	got, err := repo.GetOldestMessage(ctx, chatJID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "msg-2", got.ID)
	assert.Equal(t, int64(1700000100), got.Timestamp.Unix())
}

func TestRepository_GetOldestMessage_ReturnsNilWhenChatEmpty(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	got, err := repo.GetOldestMessage(ctx, "nonexistent@s.whatsapp.net")
	require.NoError(t, err)
	assert.Nil(t, got)
}

func TestRepository_GetChatMessages_LimitAndOffset(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chatJID := "chat-limit@s.whatsapp.net"
	seedChat(t, ctx, repo, chatJID)

	// seed 10 messages with timestamps 100..1000 (descending order expected)
	for i := 1; i <= 10; i++ {
		seedMessage(t, ctx, repo, fmt.Sprintf("msg-%02d", i), chatJID, "s@s.whatsapp.net", int64(1700000000+i*100))
	}

	// limit=3, offset=2 → should return msgs 8,7,6 (0-indexed from desc order: 10,9,8,7,...)
	got, err := repo.GetChatMessages(ctx, chatJID, 3, 2)
	require.NoError(t, err)
	assert.Len(t, got, 3)
	// descending order; offset=2 means skip top 2, so 3rd through 5th from top
	assert.Equal(t, int64(1700000800), got[0].Timestamp.Unix())
	assert.Equal(t, int64(1700000700), got[1].Timestamp.Unix())
	assert.Equal(t, int64(1700000600), got[2].Timestamp.Unix())
}

func TestRepository_SaveMessage_UpsertReplaces(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chatJID := "chat-upsert@s.whatsapp.net"
	seedChat(t, ctx, repo, chatJID)

	msg := messaging.Message{
		ID:          "msg-upsert",
		ChatJID:     chatJID,
		SenderJID:   "s@s.whatsapp.net",
		Text:        "original",
		Timestamp:   time.Unix(1700000000, 0),
		IsFromMe:    false,
		MessageType: "text",
	}
	require.NoError(t, repo.SaveMessage(ctx, msg))

	msg.Text = "replaced"
	require.NoError(t, repo.SaveMessage(ctx, msg))

	got, err := repo.GetMessageByID(ctx, msg.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "replaced", got.Text)
}

func TestRepository_SaveBulk_InsertsAll(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chatJID := "chat-bulk@s.whatsapp.net"
	seedChat(t, ctx, repo, chatJID)

	msgs := make([]messaging.Message, 50)
	for i := range msgs {
		msgs[i] = messaging.Message{
			ID:          fmt.Sprintf("bulk-msg-%03d", i),
			ChatJID:     chatJID,
			SenderJID:   "s@s.whatsapp.net",
			Text:        fmt.Sprintf("message %d", i),
			Timestamp:   time.Unix(int64(1700000000+i), 0),
			IsFromMe:    false,
			MessageType: "text",
		}
	}

	require.NoError(t, repo.SaveBulk(ctx, msgs))

	// verify a few round-trips
	got, err := repo.GetMessageByID(ctx, "bulk-msg-000")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "message 0", got.Text)

	got2, err := repo.GetMessageByID(ctx, "bulk-msg-049")
	require.NoError(t, err)
	require.NotNil(t, got2)
	assert.Equal(t, "message 49", got2.Text)
}

func TestRepository_SaveChat_UpsertMergesFields(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	// first insert with push_name only
	require.NoError(t, repo.SaveChat(ctx, messaging.Chat{
		JID:             "chat-merge@s.whatsapp.net",
		PushName:        "Push Name",
		ContactName:     "",
		LastMessageTime: time.Unix(1700000000, 0),
		UnreadCount:     1,
		IsGroup:         false,
	}))

	// second upsert: set contact_name; push_name should be preserved (COALESCE(NULLIF(...)))
	require.NoError(t, repo.SaveChat(ctx, messaging.Chat{
		JID:             "chat-merge@s.whatsapp.net",
		PushName:        "",
		ContactName:     "Contact Name",
		LastMessageTime: time.Unix(1700000100, 0),
		UnreadCount:     0,
		IsGroup:         false,
	}))

	got, err := repo.GetChatByJID(ctx, "chat-merge@s.whatsapp.net")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "Push Name", got.PushName)     // preserved
	assert.Equal(t, "Contact Name", got.ContactName) // updated
	assert.Equal(t, int64(1700000100), got.LastMessageTime.Unix())
}

func TestRepository_GetChatByJID_ReturnsNilWhenNotFound(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	got, err := repo.GetChatByJID(ctx, "nonexistent@s.whatsapp.net")
	require.NoError(t, err)
	assert.Nil(t, got)
}

func TestRepository_ListChats_OrdersByLastMessageTimeDesc(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chats := []messaging.Chat{
		{JID: "c-1@s.whatsapp.net", PushName: "Alice", LastMessageTime: time.Unix(1700000300, 0)},
		{JID: "c-2@s.whatsapp.net", PushName: "Bob", LastMessageTime: time.Unix(1700000100, 0)},
		{JID: "c-3@s.whatsapp.net", PushName: "Carol", LastMessageTime: time.Unix(1700000200, 0)},
	}
	for _, c := range chats {
		require.NoError(t, repo.SaveChat(ctx, c))
	}

	got, err := repo.ListChats(ctx, 10)
	require.NoError(t, err)
	require.Len(t, got, 3)
	assert.Equal(t, "c-1@s.whatsapp.net", got[0].JID)
	assert.Equal(t, "c-3@s.whatsapp.net", got[1].JID)
	assert.Equal(t, "c-2@s.whatsapp.net", got[2].JID)
}

func TestRepository_SearchChats_MatchesPushNameContactNameOrJID(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	require.NoError(t, repo.SaveChat(ctx, messaging.Chat{JID: "alice@s.whatsapp.net", PushName: "Alice Wonder", LastMessageTime: time.Unix(1700000000, 0)}))
	require.NoError(t, repo.SaveChat(ctx, messaging.Chat{JID: "bob@s.whatsapp.net", ContactName: "Bob Builder", LastMessageTime: time.Unix(1700000000, 0)}))
	require.NoError(t, repo.SaveChat(ctx, messaging.Chat{JID: "carol-unique@s.whatsapp.net", LastMessageTime: time.Unix(1700000000, 0)}))

	tests := []struct {
		name     string
		search   string
		expected int
	}{
		{"match by push_name", "Alice", 1},
		{"match by contact_name", "Builder", 1},
		{"match by jid", "carol-unique", 1},
		{"no match", "zzzzz", 0},
		{"match all via whatsapp.net", "whatsapp.net", 3},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := repo.SearchChats(ctx, tc.search, 10)
			require.NoError(t, err)
			assert.Len(t, got, tc.expected)
		})
	}
}

func TestRepository_SavePushNames_Upsert(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	names := map[string]string{
		"user1@s.whatsapp.net": "Alice",
		"user2@s.whatsapp.net": "Bob",
		"user3@s.whatsapp.net": "Carol",
	}

	require.NoError(t, repo.SavePushNames(ctx, names))

	name, err := repo.GetPushName(ctx, "user1@s.whatsapp.net")
	require.NoError(t, err)
	assert.Equal(t, "Alice", name)

	// upsert — update Bob's name
	require.NoError(t, repo.SavePushNames(ctx, map[string]string{"user2@s.whatsapp.net": "Robert"}))

	name2, err := repo.GetPushName(ctx, "user2@s.whatsapp.net")
	require.NoError(t, err)
	assert.Equal(t, "Robert", name2)
}

func TestRepository_GetPushName_ReturnsEmptyWhenMissing(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	name, err := repo.GetPushName(ctx, "missing@s.whatsapp.net")
	require.NoError(t, err)
	assert.Equal(t, "", name) // legacy ("", nil) semantic preserved
}

func TestRepository_LoadAllPushNames_ReturnsMap(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	input := map[string]string{
		"a@s.whatsapp.net": "Alpha",
		"b@s.whatsapp.net": "Beta",
	}
	require.NoError(t, repo.SavePushNames(ctx, input))

	got, err := repo.LoadAllPushNames(ctx)
	require.NoError(t, err)
	assert.Equal(t, "Alpha", got["a@s.whatsapp.net"])
	assert.Equal(t, "Beta", got["b@s.whatsapp.net"])
}

func TestRepository_SaveMediaMetadata_RoundTrip(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chatJID := "chat-media@s.whatsapp.net"
	seedChat(t, ctx, repo, chatJID)
	seedMessage(t, ctx, repo, "msg-media-1", chatJID, "s@s.whatsapp.net", 1700000000)

	w := 1920
	h := 1080
	d := 30
	now := time.Now().Truncate(time.Second)
	errMsg := "some error"

	meta := messaging.MediaMetadata{
		MessageID:         "msg-media-1",
		FileName:          "video.mp4",
		FileSize:          1024000,
		MimeType:          "video/mp4",
		Width:             &w,
		Height:            &h,
		Duration:          &d,
		MediaKey:          []byte("media-key"),
		DirectPath:        "/v/path",
		FileSHA256:        []byte("sha256hash"),
		FileEncSHA256:     []byte("encsha256hash"),
		FilePath:          "media/video.mp4",
		DownloadStatus:    "downloaded",
		DownloadTimestamp: &now,
		DownloadError:     errMsg,
	}

	require.NoError(t, repo.SaveMediaMetadata(ctx, meta))

	got, err := repo.GetMediaMetadata(ctx, "msg-media-1")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, meta.MessageID, got.MessageID)
	assert.Equal(t, meta.FileName, got.FileName)
	assert.Equal(t, meta.FileSize, got.FileSize)
	assert.Equal(t, meta.MimeType, got.MimeType)
	assert.Equal(t, meta.FilePath, got.FilePath)
	assert.Equal(t, meta.DownloadStatus, got.DownloadStatus)
	require.NotNil(t, got.Width)
	assert.Equal(t, w, *got.Width)
	require.NotNil(t, got.Height)
	assert.Equal(t, h, *got.Height)
	require.NotNil(t, got.Duration)
	assert.Equal(t, d, *got.Duration)
	require.NotNil(t, got.DownloadTimestamp)
	assert.Equal(t, now.Unix(), got.DownloadTimestamp.Unix())
	assert.Equal(t, errMsg, got.DownloadError)
	assert.Equal(t, []byte("sha256hash"), got.FileSHA256)
	assert.Equal(t, []byte("encsha256hash"), got.FileEncSHA256)
}

func TestRepository_GetMediaMetadata_ReturnsNilWhenNotFound(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	got, err := repo.GetMediaMetadata(ctx, "nonexistent-msg")
	require.NoError(t, err)
	assert.Nil(t, got)
}

func TestRepository_UpdateDownloadStatus_PreservesPathWhenNil(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chatJID := "chat-dl@s.whatsapp.net"
	seedChat(t, ctx, repo, chatJID)
	seedMessage(t, ctx, repo, "msg-dl-1", chatJID, "s@s.whatsapp.net", 1700000000)

	require.NoError(t, repo.SaveMediaMetadata(ctx, messaging.MediaMetadata{
		MessageID:      "msg-dl-1",
		FileName:       "file.jpg",
		FileSize:       1024,
		MimeType:       "image/jpeg",
		DownloadStatus: "pending",
		FilePath:       "media/file.jpg",
	}))

	// update status but pass nil filePath — should COALESCE to existing path
	require.NoError(t, repo.UpdateDownloadStatus(ctx, "msg-dl-1", "downloaded", nil, nil))

	got, err := repo.GetMediaMetadata(ctx, "msg-dl-1")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "downloaded", got.DownloadStatus)
	assert.Equal(t, "media/file.jpg", got.FilePath) // preserved by COALESCE(?, file_path)
}

func TestRepository_UpdateDownloadStatus_SetsError(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chatJID := "chat-dlerr@s.whatsapp.net"
	seedChat(t, ctx, repo, chatJID)
	seedMessage(t, ctx, repo, "msg-dl-err", chatJID, "s@s.whatsapp.net", 1700000000)

	require.NoError(t, repo.SaveMediaMetadata(ctx, messaging.MediaMetadata{
		MessageID:      "msg-dl-err",
		FileName:       "file.jpg",
		FileSize:       1024,
		MimeType:       "image/jpeg",
		DownloadStatus: "pending",
	}))

	dlErr := assert.AnError
	require.NoError(t, repo.UpdateDownloadStatus(ctx, "msg-dl-err", "failed", nil, dlErr))

	got, err := repo.GetMediaMetadata(ctx, "msg-dl-err")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "failed", got.DownloadStatus)
	assert.Equal(t, dlErr.Error(), got.DownloadError)
}

func TestRepository_ListMediaByType_FiltersMimePrefix(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chatJID := "chat-mtype@s.whatsapp.net"
	seedChat(t, ctx, repo, chatJID)

	for i, mime := range []string{"image/jpeg", "image/png", "video/mp4", "audio/ogg"} {
		id := fmt.Sprintf("msg-mtype-%d", i)
		seedMessage(t, ctx, repo, id, chatJID, "s@s.whatsapp.net", int64(1700000000+i))
		require.NoError(t, repo.SaveMediaMetadata(ctx, messaging.MediaMetadata{
			MessageID:      id,
			FileName:       "file",
			FileSize:       100,
			MimeType:       mime,
			DownloadStatus: "pending",
		}))
	}

	got, err := repo.ListMediaByType(ctx, "image/", 10)
	require.NoError(t, err)
	assert.Len(t, got, 2)
	for _, m := range got {
		assert.Contains(t, m.MimeType, "image/")
	}
}

func TestRepository_GetMediaByChat_JoinsMessages(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chat1 := "chat-gc1@s.whatsapp.net"
	chat2 := "chat-gc2@s.whatsapp.net"
	seedChat(t, ctx, repo, chat1)
	seedChat(t, ctx, repo, chat2)

	seedMessage(t, ctx, repo, "msg-c1-1", chat1, "s@s.whatsapp.net", 1700000001)
	seedMessage(t, ctx, repo, "msg-c1-2", chat1, "s@s.whatsapp.net", 1700000002)
	seedMessage(t, ctx, repo, "msg-c2-1", chat2, "s@s.whatsapp.net", 1700000001)

	for _, id := range []string{"msg-c1-1", "msg-c1-2", "msg-c2-1"} {
		require.NoError(t, repo.SaveMediaMetadata(ctx, messaging.MediaMetadata{
			MessageID:      id,
			FileName:       "img.jpg",
			FileSize:       500,
			MimeType:       "image/jpeg",
			DownloadStatus: "downloaded",
		}))
	}

	got, err := repo.GetMediaByChat(ctx, chat1, 10)
	require.NoError(t, err)
	assert.Len(t, got, 2)
	for _, m := range got {
		assert.Contains(t, []string{"msg-c1-1", "msg-c1-2"}, m.MessageID)
	}
}

func TestRepository_DeleteMediaMetadata_RemovesRow(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chatJID := "chat-del@s.whatsapp.net"
	seedChat(t, ctx, repo, chatJID)
	seedMessage(t, ctx, repo, "msg-del-1", chatJID, "s@s.whatsapp.net", 1700000000)

	require.NoError(t, repo.SaveMediaMetadata(ctx, messaging.MediaMetadata{
		MessageID:      "msg-del-1",
		FileName:       "file.jpg",
		FileSize:       100,
		MimeType:       "image/jpeg",
		DownloadStatus: "pending",
	}))

	// verify it exists
	got, err := repo.GetMediaMetadata(ctx, "msg-del-1")
	require.NoError(t, err)
	require.NotNil(t, got)

	// delete and verify gone
	require.NoError(t, repo.DeleteMediaMetadata(ctx, "msg-del-1"))

	got2, err := repo.GetMediaMetadata(ctx, "msg-del-1")
	require.NoError(t, err)
	assert.Nil(t, got2)
}

func TestRepository_GetChatMessagesWithNames_ResolvesDisplayNames(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chatJID := "chat-names@s.whatsapp.net"
	senderJID := "sender-names@s.whatsapp.net"

	// seed chat, push name, and message
	require.NoError(t, repo.SaveChat(ctx, messaging.Chat{
		JID:             chatJID,
		PushName:        "Chat Push Name",
		ContactName:     "Chat Contact",
		LastMessageTime: time.Unix(1700000000, 0),
	}))
	require.NoError(t, repo.SavePushNames(ctx, map[string]string{senderJID: "Sender Push Name"}))
	seedMessage(t, ctx, repo, "msg-names-1", chatJID, senderJID, 1700000000)

	got, err := repo.GetChatMessagesWithNames(ctx, chatJID, 10, 0)
	require.NoError(t, err)
	require.Len(t, got, 1)

	m := got[0]
	assert.Equal(t, "msg-names-1", m.ID)
	assert.Equal(t, "Sender Push Name", m.SenderPushName)
	assert.NotEmpty(t, m.ChatName)
}

// TestGetChatMessagesWithNames_EnrichesPhase5Fields verifies that the
// messages_with_names view (migration 009) projects the Phase-5 additive
// columns (quoted_message_id, is_view_once, is_ephemeral,
// ephemeral_expiration, deleted_at) through to MessageWithNames. Without
// this projection, MCP enrichment lines for MSG-02 / MSG-05 / MSG-06 /
// MSG-07 are invisible in get_chat_messages output (VERIFICATION Finding #1).
func TestGetChatMessagesWithNames_EnrichesPhase5Fields(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chatJID := "chat-ph5@s.whatsapp.net"
	senderJID := "sender-ph5@s.whatsapp.net"
	seedChat(t, ctx, repo, chatJID)

	deletedAt := time.Unix(1_700_000_500, 0).UTC()
	msg := messaging.Message{
		ID:                  "msg-ph5-1",
		ChatJID:             chatJID,
		SenderJID:           senderJID,
		Text:                "reply body",
		Timestamp:           time.Unix(1_700_000_400, 0),
		IsFromMe:            false,
		MessageType:         "text",
		QuotedMessageID:     "ORIGINAL_MSG_ID",
		IsViewOnce:          true,
		IsEphemeral:         true,
		EphemeralExpiration: 604800,
		DeletedAt:           &deletedAt,
	}
	require.NoError(t, repo.SaveMessage(ctx, msg))
	// DeletedAt column is not populated by SaveMessage (revoke writes it via
	// a dedicated UPDATE). Simulate the revoke UPDATE directly so the view
	// projection test exercises all 5 additive fields.
	require.NoError(t, repo.MarkMessageDeleted(ctx, msg.ID, deletedAt))

	got, err := repo.GetChatMessagesWithNames(ctx, chatJID, 10, 0)
	require.NoError(t, err)
	require.Len(t, got, 1)

	m := got[0]
	assert.Equal(t, "ORIGINAL_MSG_ID", m.QuotedMessageID, "quoted_message_id must flow through view")
	assert.True(t, m.IsViewOnce, "is_view_once must flow through view")
	assert.True(t, m.IsEphemeral, "is_ephemeral must flow through view")
	assert.Equal(t, uint32(604800), m.EphemeralExpiration, "ephemeral_expiration must flow through view")
	require.NotNil(t, m.DeletedAt, "deleted_at must flow through view")
	assert.Equal(t, deletedAt.Unix(), m.DeletedAt.Unix(), "deleted_at timestamp must be preserved")
}

func TestRepository_GetChatMessagesOlderThan_OrdersAndFiltersByTimestamp(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chatJID := "chat-older@s.whatsapp.net"
	seedChat(t, ctx, repo, chatJID)

	seedMessage(t, ctx, repo, "msg-1", chatJID, "s@s.whatsapp.net", 1700000100)
	seedMessage(t, ctx, repo, "msg-2", chatJID, "s@s.whatsapp.net", 1700000200)
	seedMessage(t, ctx, repo, "msg-3", chatJID, "s@s.whatsapp.net", 1700000300)

	// messages older than 1700000250 → should return msg-1 and msg-2
	cutoff := time.Unix(1700000250, 0)
	got, err := repo.GetChatMessagesOlderThan(ctx, chatJID, cutoff, 10)
	require.NoError(t, err)
	assert.Len(t, got, 2)
	// desc order
	assert.Equal(t, "msg-2", got[0].ID)
	assert.Equal(t, "msg-1", got[1].ID)
}

func TestRepository_SearchMessages_LikeFilter(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chatJID := "chat-search@s.whatsapp.net"
	seedChat(t, ctx, repo, chatJID)

	require.NoError(t, repo.SaveMessage(ctx, messaging.Message{
		ID: "msg-s1", ChatJID: chatJID, SenderJID: "s@s.whatsapp.net",
		Text: "hello world", Timestamp: time.Unix(1700000001, 0), MessageType: "text",
	}))
	require.NoError(t, repo.SaveMessage(ctx, messaging.Message{
		ID: "msg-s2", ChatJID: chatJID, SenderJID: "s@s.whatsapp.net",
		Text: "goodbye world", Timestamp: time.Unix(1700000002, 0), MessageType: "text",
	}))
	require.NoError(t, repo.SaveMessage(ctx, messaging.Message{
		ID: "msg-s3", ChatJID: chatJID, SenderJID: "s@s.whatsapp.net",
		Text: "foo bar", Timestamp: time.Unix(1700000003, 0), MessageType: "text",
	}))

	got, err := repo.SearchMessages(ctx, "world", 10)
	require.NoError(t, err)
	assert.Len(t, got, 2)

	got2, err := repo.SearchMessages(ctx, "foo", 10)
	require.NoError(t, err)
	assert.Len(t, got2, 1)
}

func TestRepository_SearchMessagesWithNames_LikeFilter(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chatJID := "chat-swn@s.whatsapp.net"
	seedChat(t, ctx, repo, chatJID)

	require.NoError(t, repo.SaveMessage(ctx, messaging.Message{
		ID: "msg-swn-1", ChatJID: chatJID, SenderJID: "s@s.whatsapp.net",
		Text: "matching message", Timestamp: time.Unix(1700000001, 0), MessageType: "text",
	}))
	require.NoError(t, repo.SaveMessage(ctx, messaging.Message{
		ID: "msg-swn-2", ChatJID: chatJID, SenderJID: "s@s.whatsapp.net",
		Text: "no match here", Timestamp: time.Unix(1700000002, 0), MessageType: "text",
	}))

	got, err := repo.SearchMessagesWithNames(ctx, "matching", 10)
	require.NoError(t, err)
	assert.Len(t, got, 1)
	assert.Equal(t, "msg-swn-1", got[0].ID)
}
