package whatsapp_test

import (
	"context"
	"testing"
	"time"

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
