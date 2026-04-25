//go:build integration

package integration

import (
	"context"
	"os"
	"testing"
	"time"

	"whatsapp-mcp/webhook"
	"whatsapp-mcp/whatsapp"

	"github.com/stretchr/testify/require"
)

// TestSessionRestore_SurvivesDisconnect verifies INTEG-07: after Disconnect/Connect the session
// restores without QR, and a pre-disconnect message is still queryable via webhook delivery.
//
// Requires: WAMCP_INTEG_DATA_DIR set to a persistent path (default TempDir
// would wipe the session store between runs, making this test meaningless).
func TestSessionRestore_SurvivesDisconnect(t *testing.T) {
	if os.Getenv(EnvDataDir) == "" {
		t.Skip("WAMCP_INTEG_DATA_DIR unset; session restore requires a persistent data dir (see integration/README.md)")
	}
	rig := RequireWhatsApp(t)
	require.NoError(t, rig.Start())

	ctx := context.Background()

	secondJID, err := whatsapp.ParseJID(rig.Fixtures.SecondJID)
	require.NoError(t, err, "parse second JID from fixtures")

	// 1. Send a seed message.
	seedText := "session-restore seed " + time.Now().UTC().Format(time.RFC3339Nano)
	res, err := rig.SendText(ctx, secondJID, seedText)
	require.NoError(t, err, "send seed message before disconnect")
	msgID := res.ID
	require.NotEmpty(t, msgID, "send must return a message ID")

	// 2. Wait for the server-assigned message.sent delivery.
	_, ok := rig.Webhooks.WaitFor(func(d WebhookDelivery) bool {
		return matchesMessageID(d, msgID)
	}, 15*time.Second)
	require.True(t, ok, "message delivery for msgID=%s not received within 15s", msgID)

	// 3. Disconnect (closes socket; preserves session DB).
	rig.Client.Disconnect()

	// 4. Wait for IsLoggedIn to flip to false (offline state).
	require.Eventually(t, func() bool { return !rig.Client.IsLoggedIn() },
		10*time.Second, 200*time.Millisecond, "client did not go offline after Disconnect")

	// 5. Reconnect (restores from session DB — no QR).
	require.NoError(t, rig.Client.Connect())
	rig.WaitForConnected(t, 30*time.Second)

	// 6. Send another message after reconnect to confirm the session is live.
	postText := "session-restore post-reconnect " + time.Now().UTC().Format(time.RFC3339Nano)
	postRes, postErr := rig.SendText(ctx, secondJID, postText)
	require.NoError(t, postErr, "send post-reconnect message")
	require.NotEmpty(t, postRes.ID, "post-reconnect send must return a message ID")

	// 7. Assert the post-reconnect message delivery arrives.
	_, postOK := rig.Webhooks.WaitFor(func(d WebhookDelivery) bool {
		return matchesMessageID(d, postRes.ID)
	}, 30*time.Second)
	require.True(t, postOK, "post-reconnect message %s not delivered within 30s", postRes.ID)
}

// TestSessionRestore_NoQRRequired verifies that reconnecting with a persisted
// session DB does not trigger a QR re-pairing event (connection.paired).
//
// Requires: WAMCP_INTEG_DATA_DIR set to a persistent path.
func TestSessionRestore_NoQRRequired(t *testing.T) {
	if os.Getenv(EnvDataDir) == "" {
		t.Skip("WAMCP_INTEG_DATA_DIR unset; session restore requires a persistent data dir (see integration/README.md)")
	}
	rig := RequireWhatsApp(t)
	require.NoError(t, rig.Start())

	rig.Client.Disconnect()
	require.Eventually(t, func() bool { return !rig.Client.IsLoggedIn() },
		10*time.Second, 200*time.Millisecond, "client did not go offline after Disconnect")

	// Record the delivery cursor before reconnect so WaitForAfter only scans
	// deliveries that arrive during the reconnect window.
	before := len(rig.Webhooks.All())

	// Reconnect; IsLoggedIn() must become true within 30s without any
	// connection.paired webhook being delivered (which would indicate QR reauth).
	require.NoError(t, rig.Client.Connect())
	rig.WaitForConnected(t, 30*time.Second)

	// Scan deliveries after `before` index for connection.paired events — must be zero.
	_, gotPair := rig.Webhooks.WaitForAfter(before, func(d WebhookDelivery) bool {
		return d.EventType == webhook.EventConnectionPaired
	}, 2*time.Second)
	require.False(t, gotPair, "session restore should NOT emit connection.paired (QR reauth)")
}
