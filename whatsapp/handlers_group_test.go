package whatsapp_test

import (
	"context"
	"testing"
	"time"

	"whatsapp-mcp/whatsapp"
	"whatsapp-mcp/whatsapp/whatsapptest"

	"github.com/stretchr/testify/require"
)

func TestHandleGroupInfo_UpdatesChatName_WhenNameChange(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	groupJID := "12345@g.us"
	ts := time.Unix(1_700_300_000, 0).UTC()

	mock.Emit(whatsapptest.NewGroupInfoChangeEvent(groupJID, "Cool Group", ts))

	chat, err := repo.GetChatByJID(ctx, groupJID)
	require.NoError(t, err)
	require.NotNil(t, chat, "chat row must be created for group info change")
	require.Equal(t, "Cool Group", chat.PushName, "group name is stored in PushName column")
	require.True(t, chat.IsGroup)
}

func TestHandleGroupInfo_NoOp_WhenNameEmpty(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	groupJID := "54321@g.us"
	ts := time.Unix(1_700_300_100, 0).UTC()

	mock.Emit(whatsapptest.NewGroupInfoChangeEvent(groupJID, "", ts))

	chat, err := repo.GetChatByJID(ctx, groupJID)
	require.NoError(t, err)
	require.Nil(t, chat, "empty-name GroupInfoChange must not create a chat row")
}

// TestHandleGroupMemberEvent exercises every Action branch of handleGroupMemberEvent
// (added / removed / promoted / demoted / joined / left). Each case asserts exactly
// one webhook is emitted with the correct EventType and a GroupMemberWebhookPayload
// carrying group/actor JIDs, timestamp, and the expected Members slice.
func TestHandleGroupMemberEvent(t *testing.T) {
	const (
		groupJID = "12345@g.us"
		actorJID = "5551111@s.whatsapp.net"
		memberA  = "5552222@s.whatsapp.net"
		memberB  = "5553333@s.whatsapp.net"
	)
	ts := time.Unix(1_700_400_000, 0).UTC()

	tests := []struct {
		name          string
		action        string
		members       []string
		wantEventType string
	}{
		{"added emits group.member_added", "added", []string{memberA, memberB}, "group.member_added"},
		{"removed emits group.member_removed", "removed", []string{memberA}, "group.member_removed"},
		{"promoted emits group.promoted", "promoted", []string{memberA}, "group.promoted"},
		{"demoted emits group.demoted", "demoted", []string{memberB}, "group.demoted"},
		{"joined emits group.joined", "joined", []string{}, "group.joined"},
		{"left emits group.left", "left", []string{memberA}, "group.left"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, mock, _, webhooks := newTestBench(t)

			mock.Emit(whatsapptest.NewGroupMemberEvent(groupJID, actorJID, tt.action, tt.members, ts))

			emitted := webhooks.Emitted()
			require.Len(t, emitted, 1, "expected exactly one EmitEvent call")
			require.Equal(t, tt.wantEventType, emitted[0].EventType)

			payload, ok := emitted[0].Payload.(whatsapp.GroupMemberWebhookPayload)
			require.True(t, ok, "payload must be whatsapp.GroupMemberWebhookPayload, got %T", emitted[0].Payload)
			require.Equal(t, groupJID, payload.GroupJID)
			require.Equal(t, actorJID, payload.ActorJID)
			require.Equal(t, ts.Unix(), payload.Timestamp.Unix())
			require.Equal(t, tt.members, payload.Members, "members slice round-trips verbatim")
		})
	}
}

// TestHandleGroupMetaEvent exercises every ChangeType branch of handleGroupMetaEvent
// (name / description / locked-true / locked-false / announce / picture). Each case
// asserts exactly one webhook emission with the correct EventType and a
// GroupMetaWebhookPayload carrying the ChangeType / NewValue forwarded verbatim.
//
// The "ephemeral" change_type is covered negatively: it is dropped with a warn log
// and emits no webhook (plan 05-04 explicitly keeps this as skip-with-warn since
// there is no EventGroupEphemeralChanged in the webhook taxonomy).
func TestHandleGroupMetaEvent(t *testing.T) {
	const (
		groupJID = "12345@g.us"
		actorJID = "5551111@s.whatsapp.net"
	)
	ts := time.Unix(1_700_500_000, 0).UTC()

	tests := []struct {
		name          string
		changeType    string
		newValue      string
		wantEventType string
		wantEmitCount int
	}{
		{"name emits group.subject_changed", "name", "Cool Group", "group.subject_changed", 1},
		{"description emits group.description_changed", "description", "New description", "group.description_changed", 1},
		{"locked=true emits group.locked", "locked", "true", "group.locked", 1},
		{"locked=false emits group.unlocked", "locked", "false", "group.unlocked", 1},
		{"announce emits group.announce_changed", "announce", "true", "group.announce_changed", 1},
		{"picture emits group.picture_changed", "picture", "changed", "group.picture_changed", 1},
		{"ephemeral is dropped with warn (no webhook emission)", "ephemeral", "86400", "", 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, mock, _, webhooks := newTestBench(t)

			mock.Emit(whatsapptest.NewGroupMetaEvent(groupJID, actorJID, tt.changeType, tt.newValue, ts))

			emitted := webhooks.Emitted()
			require.Len(t, emitted, tt.wantEmitCount, "unexpected emit count for %s", tt.changeType)

			if tt.wantEmitCount == 0 {
				return
			}
			require.Equal(t, tt.wantEventType, emitted[0].EventType)

			payload, ok := emitted[0].Payload.(whatsapp.GroupMetaWebhookPayload)
			require.True(t, ok, "payload must be whatsapp.GroupMetaWebhookPayload, got %T", emitted[0].Payload)
			require.Equal(t, groupJID, payload.GroupJID)
			require.Equal(t, actorJID, payload.ActorJID)
			require.Equal(t, ts.Unix(), payload.Timestamp.Unix())
			require.Equal(t, tt.changeType, payload.ChangeType, "change_type forwarded verbatim from domain")
			require.Equal(t, tt.newValue, payload.NewValue, "new_value forwarded verbatim")
		})
	}
}
