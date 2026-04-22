package messaging_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"whatsapp-mcp/storage/messaging"
)

// seedForDynamic seeds 5 messages with varying timestamps and two different senders
// for use by dynamic query tests.
func seedForDynamic(t *testing.T, ctx context.Context, repo messaging.Repository) (chatJID, sender1, sender2 string) {
	t.Helper()

	chatJID = "dyn-chat@s.whatsapp.net"
	sender1 = "sender-1@s.whatsapp.net"
	sender2 = "sender-2@s.whatsapp.net"

	require.NoError(t, repo.SaveChat(ctx, messaging.Chat{
		JID:             chatJID,
		PushName:        "Dynamic Chat",
		LastMessageTime: time.Unix(1700000500, 0),
	}))

	msgs := []messaging.Message{
		{ID: "dyn-1", ChatJID: chatJID, SenderJID: sender1, Text: "msg 1", Timestamp: time.Unix(1700000100, 0), MessageType: "text"},
		{ID: "dyn-2", ChatJID: chatJID, SenderJID: sender1, Text: "msg 2", Timestamp: time.Unix(1700000200, 0), MessageType: "text"},
		{ID: "dyn-3", ChatJID: chatJID, SenderJID: sender2, Text: "msg 3", Timestamp: time.Unix(1700000300, 0), MessageType: "text"},
		{ID: "dyn-4", ChatJID: chatJID, SenderJID: sender2, Text: "msg 4", Timestamp: time.Unix(1700000400, 0), MessageType: "text"},
		{ID: "dyn-5", ChatJID: chatJID, SenderJID: sender1, Text: "msg 5", Timestamp: time.Unix(1700000500, 0), MessageType: "text"},
	}
	for _, m := range msgs {
		require.NoError(t, repo.SaveMessage(ctx, m))
	}

	return chatJID, sender1, sender2
}

func TestRepository_GetChatMessagesWithNamesFiltered(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chatJID, sender1, _ := seedForDynamic(t, ctx, repo)

	before := time.Unix(1700000350, 0) // excludes msg-4 (400) and msg-5 (500)
	after := time.Unix(1700000150, 0)  // excludes msg-1 (100)

	tests := []struct {
		name     string
		before   *time.Time
		after    *time.Time
		sender   string
		expected int
	}{
		{"no filters", nil, nil, "", 5},
		{"before only", &before, nil, "", 3},  // 100, 200, 300
		{"after only", nil, &after, "", 4},    // 200, 300, 400, 500
		{"sender-1 only", nil, nil, sender1, 3},
		{"before+after", &before, &after, "", 2}, // 200, 300
		{"all filters", &before, &after, sender1, 1}, // 200 only
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := repo.GetChatMessagesWithNamesFiltered(ctx, chatJID, 100, tc.before, tc.after, tc.sender)
			require.NoError(t, err)
			assert.Len(t, got, tc.expected, "filter: before=%v after=%v sender=%s", tc.before, tc.after, tc.sender)
		})
	}
}

func TestRepository_SearchMessagesWithNamesFiltered(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chatJID := "search-flt@s.whatsapp.net"
	sender1 := "sndr-1@s.whatsapp.net"
	sender2 := "sndr-2@s.whatsapp.net"

	require.NoError(t, repo.SaveChat(ctx, messaging.Chat{JID: chatJID, PushName: "Search Chat", LastMessageTime: time.Unix(1700000000, 0)}))

	messages := []messaging.Message{
		{ID: "sf-1", ChatJID: chatJID, SenderJID: sender1, Text: "hello world", Timestamp: time.Unix(1700000001, 0), MessageType: "text"},
		{ID: "sf-2", ChatJID: chatJID, SenderJID: sender1, Text: "goodbye world", Timestamp: time.Unix(1700000002, 0), MessageType: "text"},
		{ID: "sf-3", ChatJID: chatJID, SenderJID: sender2, Text: "hello there", Timestamp: time.Unix(1700000003, 0), MessageType: "text"},
		{ID: "sf-4", ChatJID: chatJID, SenderJID: sender2, Text: "foo bar baz", Timestamp: time.Unix(1700000004, 0), MessageType: "text"},
	}
	for _, m := range messages {
		require.NoError(t, repo.SaveMessage(ctx, m))
	}

	tests := []struct {
		name     string
		query    string
		useGlob  bool
		sender   string
		expected int
	}{
		{"like: matches world", "world", false, "", 2},
		{"like: matches hello", "hello", false, "", 2},
		{"like: sender filter", "hello", false, sender1, 1},
		{"like: no match", "zzzzz", false, "", 0},
		{"glob: matches *hello*", "*hello*", true, "", 2},
		{"glob: matches *world*", "*world*", true, "", 2},
		{"glob: sender filter", "*world*", true, sender1, 2},
		{"glob: no match", "zzz*", true, "", 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := repo.SearchMessagesWithNamesFiltered(ctx, tc.query, tc.useGlob, tc.sender, 100)
			require.NoError(t, err)
			assert.Len(t, got, tc.expected)
		})
	}
}

func TestRepository_SearchChatsFiltered(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	chats := []messaging.Chat{
		{JID: "alice@s.whatsapp.net", PushName: "Alice Wonder", LastMessageTime: time.Unix(1700000001, 0)},
		{JID: "bob@s.whatsapp.net", ContactName: "Bob Builder", LastMessageTime: time.Unix(1700000002, 0)},
		{JID: "carol-unique@s.whatsapp.net", PushName: "Carol", LastMessageTime: time.Unix(1700000003, 0)},
	}
	for _, c := range chats {
		require.NoError(t, repo.SaveChat(ctx, c))
	}

	tests := []struct {
		name     string
		search   string
		useGlob  bool
		expected int
	}{
		// LIKE mode (fuzzy — wraps in %...%)
		{"like: push_name Alice", "Alice", false, 1},
		{"like: contact_name Bob", "Builder", false, 1},
		{"like: jid unique", "carol-unique", false, 1},
		{"like: no match", "zzzzz", false, 0},
		{"like: all via whatsapp", "whatsapp.net", false, 3},
		// GLOB mode (exact pattern — must use wildcards explicitly)
		{"glob: push_name Alice*", "Alice*", true, 1},
		{"glob: contact_name *Builder", "*Builder", true, 1},
		{"glob: jid *unique*", "*unique*", true, 1},
		{"glob: no match", "zzzzz", true, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := repo.SearchChatsFiltered(ctx, tc.search, tc.useGlob, 100)
			require.NoError(t, err)
			assert.Len(t, got, tc.expected)
		})
	}
}
