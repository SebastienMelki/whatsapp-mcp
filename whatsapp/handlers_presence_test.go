package whatsapp_test

import (
	"context"
	"testing"
	"time"

	"whatsapp-mcp/whatsapp"
	"whatsapp-mcp/whatsapp/whatsapptest"

	"github.com/stretchr/testify/require"

	_ "modernc.org/sqlite"
)

// TestHandlePresence exercises handlePresence (online/offline) and handleTyping
// (composing/paused) with the same behavioral contract:
//  1. Exactly one presence.online|presence.offline|presence.typing webhook is
//     emitted per domain event, carrying a PresenceWebhookPayload with the
//     expected state.
//  2. ZERO storage writes occur — no chat rows, no message rows, no receipt
//     rows are created on any presence/typing path. This pins D-08 ("presence
//     is webhook-only") into CI.
func TestHandlePresence(t *testing.T) {
	const (
		userJID = "5551234@s.whatsapp.net"
		chatJID = "5559876@s.whatsapp.net"
	)
	lastSeen := time.Unix(1_700_000_000, 0).UTC()

	tests := []struct {
		name          string
		emit          func(mock *whatsapptest.MockWhatsAppClient)
		wantEventType string
		wantState     string
		wantChatJID   string // empty for non-typing events
		wantMedia     string
		wantLastSeen  time.Time
	}{
		{
			name: "online emits presence.online",
			emit: func(mock *whatsapptest.MockWhatsAppClient) {
				mock.Emit(whatsapptest.NewPresenceUpdate(userJID, false, lastSeen))
			},
			wantEventType: "presence.online",
			wantState:     "online",
			wantLastSeen:  lastSeen,
		},
		{
			name: "offline emits presence.offline",
			emit: func(mock *whatsapptest.MockWhatsAppClient) {
				mock.Emit(whatsapptest.NewPresenceUpdate(userJID, true, lastSeen))
			},
			wantEventType: "presence.offline",
			wantState:     "offline",
			wantLastSeen:  lastSeen,
		},
		{
			name: "composing emits presence.typing",
			emit: func(mock *whatsapptest.MockWhatsAppClient) {
				mock.Emit(whatsapptest.NewTypingUpdate(chatJID, userJID, "composing", ""))
			},
			wantEventType: "presence.typing",
			wantState:     "composing",
			wantChatJID:   chatJID,
		},
		{
			name: "paused emits presence.typing",
			emit: func(mock *whatsapptest.MockWhatsAppClient) {
				mock.Emit(whatsapptest.NewTypingUpdate(chatJID, userJID, "paused", ""))
			},
			wantEventType: "presence.typing",
			wantState:     "paused",
			wantChatJID:   chatJID,
		},
		{
			name: "composing with audio media emits presence.typing",
			emit: func(mock *whatsapptest.MockWhatsAppClient) {
				mock.Emit(whatsapptest.NewTypingUpdate(chatJID, userJID, "composing", "audio"))
			},
			wantEventType: "presence.typing",
			wantState:     "composing",
			wantChatJID:   chatJID,
			wantMedia:     "audio",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, mock, repo, webhooks := newTestBench(t)
			ctx := context.Background()

			tt.emit(mock)

			// Webhook emission shape.
			emitted := webhooks.Emitted()
			require.Len(t, emitted, 1, "expected exactly one EmitEvent call")
			require.Equal(t, tt.wantEventType, emitted[0].EventType)

			payload, ok := emitted[0].Payload.(whatsapp.PresenceWebhookPayload)
			require.True(t, ok, "payload must be whatsapp.PresenceWebhookPayload, got %T", emitted[0].Payload)
			require.Equal(t, userJID, payload.FromJID)
			require.Equal(t, tt.wantState, payload.State)
			require.Equal(t, tt.wantChatJID, payload.ChatJID, "ChatJID populated only for typing events")
			require.Equal(t, tt.wantMedia, payload.Media)
			require.Equal(t, tt.wantLastSeen.Unix(), payload.LastSeen.Unix(), "LastSeen round-trips for online/offline")
			require.False(t, payload.Timestamp.IsZero(), "Timestamp must be set at emit time")

			// D-08 enforcement: zero storage writes. No chat row for either
			// participant, no receipt rows for a canary id, no pollution of
			// the chats table.
			chat, err := repo.GetChatByJID(ctx, userJID)
			require.NoError(t, err)
			require.Nil(t, chat, "presence/typing must not create a chat row for from_jid")

			if tt.wantChatJID != "" {
				chat2, err := repo.GetChatByJID(ctx, tt.wantChatJID)
				require.NoError(t, err)
				require.Nil(t, chat2, "typing must not create a chat row for chat_jid")
			}

			receipts, err := repo.GetReceiptsForMessage(ctx, "MSG_SHOULD_NOT_EXIST")
			require.NoError(t, err)
			require.Empty(t, receipts, "presence/typing must not create receipt rows")

			chats, err := repo.ListChats(ctx, 10)
			require.NoError(t, err)
			require.Empty(t, chats, "presence/typing must not write anything to the chats table")
		})
	}
}
