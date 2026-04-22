// Handler tests for Phase-5 MCP tools (MCP-01 / MCP-03).
//
// Per CLAUDE.md §Testing we run a real in-memory SQLite database with
// migrations applied via storage/storetest.NewTestDB — the messaging
// repository is not mocked. The *whatsapp.Client is set to nil because
// the handlers under test here never touch it (the send / load-more /
// my-info paths are exercised elsewhere).
package mcp

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"whatsapp-mcp/storage/messaging"
	"whatsapp-mcp/storage/storetest"
)

// newTestBench spins up a fresh MCPServer wired to an in-memory SQLite
// messaging repo. Timezone is fixed to UTC so formatted timestamps in
// responses are deterministic across developer machines.
func newTestBench(t *testing.T) (*MCPServer, messaging.Repository, context.Context) {
	t.Helper()
	db := storetest.NewTestDB(t)
	repo := messaging.NewRepository(db)
	srv := NewMCPServer(nil, repo, time.UTC)
	return srv, repo, t.Context()
}

// textOf pulls the first text-content string out of a (result, err)
// tuple. Go permits passing a multi-valued return as the sole argument
// list to a function that accepts exactly those types, so we keep the
// test-local helper narrow with only the two tuple fields as parameters.
// Per-test assertion context comes from assert.Contains(t, out, ...).
func textOf(result *mcp.CallToolResult, err error) string {
	if err != nil {
		panic("handler returned error: " + err.Error())
	}
	if result == nil {
		panic("handler returned nil result")
	}
	if len(result.Content) == 0 {
		panic("handler returned empty content")
	}
	text, ok := result.Content[0].(mcp.TextContent)
	if !ok {
		panic("handler returned non-text content")
	}
	return text.Text
}

// makeRequest constructs a CallToolRequest carrying the given arguments.
func makeRequest(name string, args map[string]any) mcp.CallToolRequest {
	return mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Name:      name,
			Arguments: args,
		},
	}
}

// seedChat is a test-local chat seeder matching storage/messaging tests.
func seedChat(t *testing.T, ctx context.Context, repo messaging.Repository, jid string) {
	t.Helper()
	require.NoError(t, repo.SaveChat(ctx, messaging.Chat{
		JID:             jid,
		PushName:        "Test Chat",
		LastMessageTime: time.Unix(1700000000, 0).UTC(),
	}))
}

// seedMessage writes a minimal text message and returns it for assertions.
func seedMessage(t *testing.T, ctx context.Context, repo messaging.Repository, id, chatJID, senderJID string) messaging.Message {
	t.Helper()
	msg := messaging.Message{
		ID:          id,
		ChatJID:     chatJID,
		SenderJID:   senderJID,
		Text:        "hello " + id,
		Timestamp:   time.Unix(1700000000, 0).UTC(),
		IsFromMe:    false,
		MessageType: "text",
	}
	require.NoError(t, repo.SaveMessage(ctx, msg))
	return msg
}

// =============================================================================
// get_reactions_for_message
// =============================================================================

func TestGetReactionsForMessage_HappyPath(t *testing.T) {
	srv, repo, ctx := newTestBench(t)

	seedChat(t, ctx, repo, "chat1@s.whatsapp.net")
	seedMessage(t, ctx, repo, "M1", "chat1@s.whatsapp.net", "alice@s.whatsapp.net")

	require.NoError(t, repo.SaveReaction(ctx, messaging.Reaction{
		TargetMessageID: "M1",
		ChatJID:         "chat1@s.whatsapp.net",
		SenderJID:       "bob@s.whatsapp.net",
		Emoji:           "👍",
		Timestamp:       time.Unix(1700000100, 0).UTC(),
	}))
	require.NoError(t, repo.SaveReaction(ctx, messaging.Reaction{
		TargetMessageID: "M1",
		ChatJID:         "chat1@s.whatsapp.net",
		SenderJID:       "carol@s.whatsapp.net",
		Emoji:           "❤",
		Timestamp:       time.Unix(1700000200, 0).UTC(),
	}))

	out := textOf(srv.handleGetReactionsForMessage(ctx, makeRequest("get_reactions_for_message", map[string]any{
		"message_id": "M1",
	})))

	assert.Contains(t, out, "👍")
	assert.Contains(t, out, "❤")
	assert.Contains(t, out, "bob@s.whatsapp.net")
	assert.Contains(t, out, "carol@s.whatsapp.net")
}

func TestGetReactionsForMessage_NoReactions(t *testing.T) {
	srv, _, ctx := newTestBench(t)

	out := textOf(srv.handleGetReactionsForMessage(ctx, makeRequest("get_reactions_for_message", map[string]any{
		"message_id": "unknown",
	})))

	assert.Equal(t, "(no reactions)", out)
}

func TestGetReactionsForMessage_MissingParam(t *testing.T) {
	srv, _, ctx := newTestBench(t)

	result, err := srv.handleGetReactionsForMessage(ctx, makeRequest("get_reactions_for_message", map[string]any{}))
	require.NoError(t, err)
	require.NotNil(t, result)
	assert.True(t, result.IsError, "missing message_id must surface as tool error")
}

// =============================================================================
// get_edit_history
// =============================================================================

func TestGetEditHistory_HappyPath(t *testing.T) {
	srv, repo, ctx := newTestBench(t)

	seedChat(t, ctx, repo, "chat2@s.whatsapp.net")
	seedMessage(t, ctx, repo, "M2", "chat2@s.whatsapp.net", "alice@s.whatsapp.net")

	require.NoError(t, repo.SaveEditHistory(ctx, messaging.EditHistoryEntry{
		MessageID:  "M2",
		EditedAt:   time.Unix(1700001000, 0).UTC(),
		OldContent: "hello M2",
		NewContent: "hello M2 (edit 1)",
	}))
	require.NoError(t, repo.SaveEditHistory(ctx, messaging.EditHistoryEntry{
		MessageID:  "M2",
		EditedAt:   time.Unix(1700002000, 0).UTC(),
		OldContent: "hello M2 (edit 1)",
		NewContent: "hello M2 (edit 2)",
	}))

	out := textOf(srv.handleGetEditHistory(ctx, makeRequest("get_edit_history", map[string]any{
		"message_id": "M2",
	})))

	assert.Contains(t, out, "hello M2")
	assert.Contains(t, out, "hello M2 (edit 1)")
	assert.Contains(t, out, "hello M2 (edit 2)")
	assert.Contains(t, out, "2 edits")
}

func TestGetEditHistory_Empty(t *testing.T) {
	srv, _, ctx := newTestBench(t)

	out := textOf(srv.handleGetEditHistory(ctx, makeRequest("get_edit_history", map[string]any{
		"message_id": "never-edited",
	})))

	assert.Equal(t, "(no edits)", out)
}

// =============================================================================
// get_poll_votes
// =============================================================================

func TestGetPollVotes_HappyPath(t *testing.T) {
	srv, repo, ctx := newTestBench(t)

	seedChat(t, ctx, repo, "chat3@s.whatsapp.net")
	seedMessage(t, ctx, repo, "POLL1", "chat3@s.whatsapp.net", "alice@s.whatsapp.net")

	// 3 options.
	for i, name := range []string{"Pizza", "Sushi", "Tacos"} {
		require.NoError(t, repo.SavePollOption(ctx, messaging.PollOption{
			PollMessageID: "POLL1",
			OptionIndex:   i,
			OptionName:    name,
			OptionHash:    []byte(fmt.Sprintf("h-%d", i)),
		}))
	}

	// 2 voters.
	require.NoError(t, repo.SavePollVote(ctx, messaging.PollVote{
		PollMessageID:   "POLL1",
		VoterJID:        "bob@s.whatsapp.net",
		SelectedIndices: []int{0},
		VotedAt:         time.Unix(1700001000, 0).UTC(),
	}))
	require.NoError(t, repo.SavePollVote(ctx, messaging.PollVote{
		PollMessageID:   "POLL1",
		VoterJID:        "carol@s.whatsapp.net",
		SelectedIndices: []int{1, 2},
		VotedAt:         time.Unix(1700002000, 0).UTC(),
	}))

	out := textOf(srv.handleGetPollVotes(ctx, makeRequest("get_poll_votes", map[string]any{
		"message_id": "POLL1",
	})))

	assert.Contains(t, out, "bob@s.whatsapp.net")
	assert.Contains(t, out, "Pizza")
	assert.Contains(t, out, "carol@s.whatsapp.net")
	assert.Contains(t, out, "Sushi")
	assert.Contains(t, out, "Tacos")
}

func TestGetPollVotes_Empty(t *testing.T) {
	srv, _, ctx := newTestBench(t)

	out := textOf(srv.handleGetPollVotes(ctx, makeRequest("get_poll_votes", map[string]any{
		"message_id": "NOPOLL",
	})))

	assert.Equal(t, "(no votes)", out)
}

// =============================================================================
// get_call_log
// =============================================================================

func TestGetCallLog_HappyPath(t *testing.T) {
	srv, repo, ctx := newTestBench(t)

	seedChat(t, ctx, repo, "chat4@s.whatsapp.net")

	for i := 0; i < 3; i++ {
		require.NoError(t, repo.SaveCallEvent(ctx, messaging.CallLogEntry{
			CallID:    fmt.Sprintf("call-%d", i),
			ChatJID:   "chat4@s.whatsapp.net",
			CallerJID: "alice@s.whatsapp.net",
			EventType: "offer",
			Timestamp: time.Unix(int64(1700000000+i), 0).UTC(),
		}))
	}

	out := textOf(srv.handleGetCallLog(ctx, makeRequest("get_call_log", map[string]any{
		"chat_jid": "chat4@s.whatsapp.net",
	})))

	assert.Contains(t, out, "3 events")
	// The 3 rows should be in the response — count by caller occurrences.
	assert.Equal(t, 3, countSubstring(out, "alice@s.whatsapp.net"))
}

func TestGetCallLog_LimitParam(t *testing.T) {
	srv, repo, ctx := newTestBench(t)

	seedChat(t, ctx, repo, "chat5@s.whatsapp.net")

	for i := 0; i < 10; i++ {
		require.NoError(t, repo.SaveCallEvent(ctx, messaging.CallLogEntry{
			CallID:    fmt.Sprintf("lim-%d", i),
			ChatJID:   "chat5@s.whatsapp.net",
			CallerJID: "alice@s.whatsapp.net",
			EventType: "offer",
			Timestamp: time.Unix(int64(1700000000+i), 0).UTC(),
		}))
	}

	out := textOf(srv.handleGetCallLog(ctx, makeRequest("get_call_log", map[string]any{
		"chat_jid": "chat5@s.whatsapp.net",
		"limit":    float64(5),
	})))

	assert.Contains(t, out, "5 events")
}

func TestGetCallLog_LimitCapped(t *testing.T) {
	srv, repo, ctx := newTestBench(t)

	seedChat(t, ctx, repo, "chat6@s.whatsapp.net")

	// Only 1 row so the response won't exceed 200 regardless — but we
	// still want to prove that passing limit=500 doesn't error and the
	// repo receives a sane limit. The cap is enforced in the handler.
	require.NoError(t, repo.SaveCallEvent(ctx, messaging.CallLogEntry{
		CallID:    "cap-1",
		ChatJID:   "chat6@s.whatsapp.net",
		CallerJID: "alice@s.whatsapp.net",
		EventType: "offer",
		Timestamp: time.Unix(1700000000, 0).UTC(),
	}))

	result, err := srv.handleGetCallLog(ctx, makeRequest("get_call_log", map[string]any{
		"chat_jid": "chat6@s.whatsapp.net",
		"limit":    float64(500),
	}))
	require.NoError(t, err)
	require.NotNil(t, result)
	require.False(t, result.IsError)
}

func TestGetCallLog_Empty(t *testing.T) {
	srv, _, ctx := newTestBench(t)

	out := textOf(srv.handleGetCallLog(ctx, makeRequest("get_call_log", map[string]any{
		"chat_jid": "silent@s.whatsapp.net",
	})))

	assert.Equal(t, "(no calls)", out)
}

// =============================================================================
// get_chat_receipts
// =============================================================================

func TestGetChatReceipts_HappyPath(t *testing.T) {
	srv, repo, ctx := newTestBench(t)

	seedChat(t, ctx, repo, "chat7@s.whatsapp.net")
	seedMessage(t, ctx, repo, "R1", "chat7@s.whatsapp.net", "me@s.whatsapp.net")

	for i, kind := range []string{"delivered", "read", "played"} {
		require.NoError(t, repo.SaveReceipt(ctx, messaging.Receipt{
			MessageID:    "R1",
			ChatJID:      "chat7@s.whatsapp.net",
			RecipientJID: fmt.Sprintf("peer%d@s.whatsapp.net", i),
			ReceiptType:  kind,
			ReceivedAt:   time.Unix(int64(1700000000+i*10), 0).UTC(),
		}))
	}

	out := textOf(srv.handleGetChatReceipts(ctx, makeRequest("get_chat_receipts", map[string]any{
		"message_id": "R1",
	})))

	assert.Contains(t, out, "delivered")
	assert.Contains(t, out, "read")
	assert.Contains(t, out, "played")
	assert.Contains(t, out, "3)")
}

func TestGetChatReceipts_Empty(t *testing.T) {
	srv, _, ctx := newTestBench(t)

	out := textOf(srv.handleGetChatReceipts(ctx, makeRequest("get_chat_receipts", map[string]any{
		"message_id": "nothing",
	})))

	assert.Equal(t, "(no receipts)", out)
}

// =============================================================================
// D-07 regression guard: existing tools unchanged when no enrichment data.
// =============================================================================

// TestExistingToolsUnchangedWhenNoEnrichmentData pins the byte-level output
// of get_chat_messages against a plain chat (no reactions, edits, quotes,
// view-once, ephemeral). appendMessageEnrichments MUST be a no-op in this
// path — any regression that changes the existing format will fail here.
func TestExistingToolsUnchangedWhenNoEnrichmentData(t *testing.T) {
	srv, repo, ctx := newTestBench(t)

	seedChat(t, ctx, repo, "plain@s.whatsapp.net")
	seedMessage(t, ctx, repo, "P1", "plain@s.whatsapp.net", "alice@s.whatsapp.net")

	out := textOf(srv.handleGetChatMessages(ctx, makeRequest("get_chat_messages", map[string]any{
		"chat_jid": "plain@s.whatsapp.net",
	})))

	// Prior shape of get_chat_messages — one header line + one message line.
	// Unix 1700000000 == 2023-11-14 22:13:20 UTC (formatTime emits HH:MM:SS).
	expected := "Retrieved 1 messages from chat plain@s.whatsapp.net:\n\n" +
		"[22:13:20] ← alice@s.whatsapp.net: hello P1\n"
	assert.Equal(t, expected, out, "plain message must render exactly as Phase-4 did (D-07 additive-only)")

	// Same invariant for search_messages.
	out2 := textOf(srv.handleSearchMessages(ctx, makeRequest("search_messages", map[string]any{
		"query": "hello",
	})))
	// search_messages format: header then per-row entries + trailing newline.
	assert.Contains(t, out2, "Found 1 messages matching 'hello'")
	assert.Contains(t, out2, "hello P1")
	// No enrichment markers should appear.
	assert.NotContains(t, out2, "Reactions:")
	assert.NotContains(t, out2, "Edited:")
	assert.NotContains(t, out2, "In reply to:")
	assert.NotContains(t, out2, "[View Once]")
	assert.NotContains(t, out2, "[Ephemeral")
}

// TestGetChatMessages_WithEnrichment exercises the additive path so we
// prove the new lines do appear when the underlying data is present.
func TestGetChatMessages_WithEnrichment(t *testing.T) {
	srv, repo, ctx := newTestBench(t)

	seedChat(t, ctx, repo, "rich@s.whatsapp.net")

	// Message with quoted_message_id and view-once flag set.
	msg := messaging.Message{
		ID:              "E1",
		ChatJID:         "rich@s.whatsapp.net",
		SenderJID:       "alice@s.whatsapp.net",
		Text:            "rich message",
		Timestamp:       time.Unix(1700000000, 0).UTC(),
		MessageType:     "text",
		QuotedMessageID: "ORIGINAL",
		IsViewOnce:      true,
	}
	require.NoError(t, repo.SaveMessage(ctx, msg))

	// Reaction on E1.
	require.NoError(t, repo.SaveReaction(ctx, messaging.Reaction{
		TargetMessageID: "E1",
		ChatJID:         "rich@s.whatsapp.net",
		SenderJID:       "bob@s.whatsapp.net",
		Emoji:           "👍",
		Timestamp:       time.Unix(1700000500, 0).UTC(),
	}))

	// Edit on E1.
	require.NoError(t, repo.SaveEditHistory(ctx, messaging.EditHistoryEntry{
		MessageID:  "E1",
		EditedAt:   time.Unix(1700000600, 0).UTC(),
		OldContent: "rich message",
		NewContent: "rich message edited",
	}))

	out := textOf(srv.handleGetChatMessages(ctx, makeRequest("get_chat_messages", map[string]any{
		"chat_jid": "rich@s.whatsapp.net",
	})))

	assert.Contains(t, out, "Reactions: 👍")
	assert.Contains(t, out, "Edited:")
	assert.Contains(t, out, "edited 1 time")
	// NOTE: QuotedMessageID / IsViewOnce / IsEphemeral live on the Phase-5
	// messages row but are not yet projected through the
	// messages_with_names view that backs GetChatMessagesWithNames. The
	// enrichment helper DOES emit them when non-zero (see
	// TestEnrichmentHelper_QuotedAndViewOnce), so surfacing them via
	// get_chat_messages is an additional storage/messaging view change
	// (out of scope for this plan — files_modified is mcp/* only).
}

// TestEnrichmentHelper_QuotedAndViewOnce exercises appendMessageEnrichments
// directly with a synthesised MessageWithNames so we prove the enrichment
// writer itself emits "In reply to" and "[View Once]" when the fields are
// present. Once storage/messaging/sql/queries/ projects those columns
// through messages_with_names, get_chat_messages will surface them
// automatically — no mcp/ change needed.
func TestEnrichmentHelper_QuotedAndViewOnce(t *testing.T) {
	srv, _, ctx := newTestBench(t)

	msg := messaging.MessageWithNames{
		Message: messaging.Message{
			ID:                  "syn-1",
			ChatJID:             "chat@s.whatsapp.net",
			SenderJID:           "alice@s.whatsapp.net",
			Text:                "synthetic",
			Timestamp:           time.Unix(1700000000, 0).UTC(),
			QuotedMessageID:     "ORIG",
			IsViewOnce:          true,
			IsEphemeral:         true,
			EphemeralExpiration: 604800,
		},
	}

	var sb strings.Builder
	srv.appendMessageEnrichments(ctx, &sb, msg, "   ")

	out := sb.String()
	assert.Contains(t, out, "In reply to: ORIG")
	assert.Contains(t, out, "[View Once]")
	assert.Contains(t, out, "[Ephemeral: expires in 604800s]")
}

// countSubstring returns the number of non-overlapping occurrences of sub
// in s — small test helper used by TestGetCallLog_HappyPath so we don't
// pull in strings.Count noise elsewhere.
func countSubstring(s, sub string) int {
	n := 0
	for i := 0; i+len(sub) <= len(s); {
		if s[i:i+len(sub)] == sub {
			n++
			i += len(sub)
		} else {
			i++
		}
	}
	return n
}
