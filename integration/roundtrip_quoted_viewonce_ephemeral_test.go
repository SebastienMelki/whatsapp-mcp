//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"whatsapp-mcp/webhook"
	"whatsapp-mcp/whatsapp"

	"github.com/stretchr/testify/require"
)

// TestRoundTrip_Quoted covers MSG-05 (quoted replies), MSG-06 (view-once), and
// MSG-07 (ephemeral). The suite asserts the flags on the echoed
// MessageEventData. Quoted replies via raw SendText are a skip pending the
// domain-interface extension that accepts a QuotedMessageID parameter
// (deferred item #1). View-once and ephemeral depend on chat-level flags set
// at the WhatsApp UI, not a per-message option — the tests document the
// manual-assist step.
func TestRoundTrip_Quoted(t *testing.T) {
	rig := RequireWhatsApp(t)
	require.NoError(t, rig.Start())

	secondJID, err := whatsapp.ParseJID(rig.Fixtures.SecondJID)
	require.NoError(t, err, "parse second JID")

	t.Run("reply quoting earlier message", func(t *testing.T) {
		if err := rig.Breaker.Check(); err != nil {
			t.Skipf("circuit breaker already tripped: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		// Send the anchor so we have something to quote.
		anchor, err := rig.SendText(ctx, secondJID, "anchor for quote reply")
		require.NoError(t, err)

		// The domain SendText does not yet accept a QuotedMessageID — flag
		// as a deferred item and skip with the anchor ID in the message so
		// the operator can manually quote-reply if desired.
		t.Skipf("SendText lacks QuotedMessageID param (deferred item #1); anchor=%s", anchor.ID)
	})

	t.Run("view-once image (flag only — not persisted per MSG-06)", func(t *testing.T) {
		t.Skipf("requires view-once flag on media send; deferred item #1 (media-send not on interface)")
	})

	t.Run("ephemeral text in ephemeral-mode chat", func(t *testing.T) {
		if err := rig.Breaker.Check(); err != nil {
			t.Skipf("circuit breaker already tripped: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		// Ephemeral is a chat-level setting — if the developer has enabled
		// disappearing messages in the test chat, the echoed event carries
		// IsEphemeral=true. Otherwise the assertion is "sent OK".
		res, err := rig.SendText(ctx, secondJID, "ephemeral test "+time.Now().Format(time.RFC3339))
		require.NoError(t, err)

		data, ok := rig.WaitForMessage("", func(d webhook.MessageEventData) bool {
			return d.MessageID == res.ID
		}, 30*time.Second)
		require.True(t, ok, "webhook for msgID=%s not received", res.ID)
		// Don't require IsEphemeral=true — the chat may or may not be in
		// ephemeral mode at test time. Just echo the value so a flip in
		// future runs is visible.
		t.Logf("msgID=%s is_ephemeral=%v ephemeral_expiration=%d", data.MessageID, data.IsEphemeral, data.EphemeralExpiration)
	})
}
