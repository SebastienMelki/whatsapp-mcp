package whatsapp_test

import (
	"context"
	"testing"

	"whatsapp-mcp/whatsapp/whatsapptest"

	"github.com/stretchr/testify/require"
)

// handleContact + handlePushName are log-only today — no repo writes. These
// tests pin that behaviour so future regressions to handler surface get caught.

func TestHandleContact_LogsOnly(t *testing.T) {
	_, mock, repo, webhooks := newTestBench(t)
	ctx := context.Background()

	contactJID := "5551@s.whatsapp.net"

	mock.Emit(whatsapptest.NewContactUpdateEvent(contactJID, "Alice Example", "Alice"))

	chat, err := repo.GetChatByJID(ctx, contactJID)
	require.NoError(t, err)
	require.Nil(t, chat, "ContactUpdate must not create a chat row")

	msg, err := repo.GetMessageByID(ctx, "")
	require.NoError(t, err)
	require.Nil(t, msg)

	require.Empty(t, webhooks.Captured(), "ContactUpdate must not emit webhooks")
}

func TestHandlePushName_LogsOnly(t *testing.T) {
	_, mock, repo, webhooks := newTestBench(t)
	ctx := context.Background()

	jid := "5552@s.whatsapp.net"

	mock.Emit(whatsapptest.NewPushNameUpdateEvent(jid, "Bob"))

	// Push name is cached in the adapter — no direct repo write from the
	// domain handler. GetPushName should remain empty because SavePushNames
	// is only called from message / history handlers.
	name, err := repo.GetPushName(ctx, jid)
	require.NoError(t, err)
	require.Empty(t, name, "PushNameUpdate must not persist push names directly")

	chat, err := repo.GetChatByJID(ctx, jid)
	require.NoError(t, err)
	require.Nil(t, chat, "PushNameUpdate must not create a chat row")

	require.Empty(t, webhooks.Captured(), "PushNameUpdate must not emit webhooks")
}
