package whatsapp_test

import (
	"testing"
	"time"

	"whatsapp-mcp/whatsapp"
	"whatsapp-mcp/whatsapp/whatsapptest"

	"github.com/stretchr/testify/require"
)

// TestHandleAppState exercises every Action → chat.* EventType mapping of
// handleAppState (11 subtests). Each asserts exactly one EmitEvent call with
// the correct event type and a ChatActionWebhookPayload carrying chat JID,
// timestamp, and action forwarded verbatim. Webhook-only per D-10 — the
// in-memory repo is NOT asserted on because no storage writes are expected,
// and every other handler in the bench leaves the repo untouched by
// construction (handleAppState has no repo call path to exercise).
func TestHandleAppState(t *testing.T) {
	const chatJID = "5551112222@s.whatsapp.net"
	ts := time.Unix(1_700_600_000, 0).UTC()

	tests := []struct {
		name          string
		action        string
		wantEventType string
	}{
		{"pinned emits chat.pinned", "pinned", "chat.pinned"},
		{"unpinned emits chat.unpinned", "unpinned", "chat.unpinned"},
		{"archived emits chat.archived", "archived", "chat.archived"},
		{"unarchived emits chat.unarchived", "unarchived", "chat.unarchived"},
		{"muted emits chat.muted", "muted", "chat.muted"},
		{"unmuted emits chat.unmuted", "unmuted", "chat.unmuted"},
		{"starred emits chat.starred", "starred", "chat.starred"},
		{"unstarred emits chat.unstarred", "unstarred", "chat.unstarred"},
		{"deleted emits chat.deleted", "deleted", "chat.deleted"},
		{"read_all emits chat.read_all", "read_all", "chat.read_all"},
		{"unread_all emits chat.unread_all", "unread_all", "chat.unread_all"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, mock, repo, webhooks := newTestBench(t)

			mock.Emit(whatsapptest.NewAppStateEvent(chatJID, tt.action, "", ts))

			emitted := webhooks.Emitted()
			require.Len(t, emitted, 1, "expected exactly one EmitEvent call")
			require.Equal(t, tt.wantEventType, emitted[0].EventType)

			payload, ok := emitted[0].Payload.(whatsapp.ChatActionWebhookPayload)
			require.True(t, ok, "payload must be whatsapp.ChatActionWebhookPayload, got %T", emitted[0].Payload)
			require.Equal(t, chatJID, payload.ChatJID)
			require.Equal(t, tt.action, payload.Action)
			require.Equal(t, ts.Unix(), payload.Timestamp.Unix())

			// D-10: zero storage writes. The bench repo is fresh per-test,
			// so any chat/message row would be visible via a direct query.
			chat, err := repo.GetChatByJID(t.Context(), chatJID)
			require.NoError(t, err)
			require.Nil(t, chat, "handleAppState must not create any chat row (webhook-only)")
		})
	}
}

// TestHandleAppState_NoWebhookMapping covers Action values the adapter emits
// for which there is deliberately no chat.* mapping ("cleared",
// "message_deleted_for_me", "push_name_changed", "unarchive_setting_changed",
// "status_muted", "status_unmuted"). These are log-only per D-10 and must
// emit zero webhooks.
func TestHandleAppState_NoWebhookMapping(t *testing.T) {
	const chatJID = "5551112222@s.whatsapp.net"
	ts := time.Unix(1_700_600_500, 0).UTC()

	actions := []string{
		"cleared",
		"message_deleted_for_me",
		"push_name_changed",
		"unarchive_setting_changed",
		"status_muted",
		"status_unmuted",
	}

	for _, action := range actions {
		t.Run("no-emit for "+action, func(t *testing.T) {
			_, mock, _, webhooks := newTestBench(t)

			mock.Emit(whatsapptest.NewAppStateEvent(chatJID, action, "", ts))

			require.Len(t, webhooks.Emitted(), 0, "expected zero webhook emissions for %q", action)
		})
	}
}

// TestHandleLabelEvent exercises every Action → label.* EventType mapping of
// handleLabelEvent (3 logical subtests, 5 input cases). Each asserts exactly
// one EmitEvent call with the correct event type and a LabelWebhookPayload
// carrying label ID, chat/message (when present), timestamp, and action
// forwarded verbatim.
func TestHandleLabelEvent(t *testing.T) {
	const (
		labelID = "label-42"
		chatJID = "5551112222@s.whatsapp.net"
		msgID   = "MSG-ID-001"
	)
	ts := time.Unix(1_700_700_000, 0).UTC()

	tests := []struct {
		name          string
		action        string
		chatJID       string
		messageID     string
		wantEventType string
	}{
		{"chat_labeled emits label.associated", "chat_labeled", chatJID, "", "label.associated"},
		{"message_labeled emits label.associated", "message_labeled", chatJID, msgID, "label.associated"},
		{"chat_unlabeled emits label.disassociated", "chat_unlabeled", chatJID, "", "label.disassociated"},
		{"message_unlabeled emits label.disassociated", "message_unlabeled", chatJID, msgID, "label.disassociated"},
		{"edited emits label.edited", "edited", "", "", "label.edited"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, mock, repo, webhooks := newTestBench(t)

			evt := whatsapptest.NewLabelEvent(labelID, tt.chatJID, tt.messageID, tt.action, ts)
			if tt.action == "edited" {
				evt.LabelName = "Important"
				evt.LabelColor = "3"
			}
			mock.Emit(evt)

			emitted := webhooks.Emitted()
			require.Len(t, emitted, 1, "expected exactly one EmitEvent call")
			require.Equal(t, tt.wantEventType, emitted[0].EventType)

			payload, ok := emitted[0].Payload.(whatsapp.LabelWebhookPayload)
			require.True(t, ok, "payload must be whatsapp.LabelWebhookPayload, got %T", emitted[0].Payload)
			require.Equal(t, labelID, payload.LabelID)
			require.Equal(t, tt.chatJID, payload.ChatJID)
			require.Equal(t, tt.messageID, payload.MessageID)
			require.Equal(t, tt.action, payload.Action)
			require.Equal(t, ts.Unix(), payload.Timestamp.Unix())

			if tt.action == "edited" {
				require.Equal(t, "Important", payload.LabelName)
				require.Equal(t, "3", payload.LabelColor)
			}

			// D-10: zero storage writes.
			if tt.chatJID != "" {
				chat, err := repo.GetChatByJID(t.Context(), tt.chatJID)
				require.NoError(t, err)
				require.Nil(t, chat, "handleLabelEvent must not create any chat row (webhook-only)")
			}
		})
	}
}
