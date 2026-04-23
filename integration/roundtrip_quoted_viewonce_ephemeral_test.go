//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"whatsapp-mcp/webhook"
	"whatsapp-mcp/whatsapp"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRoundTrip_Quoted covers MSG-05 (quoted replies), MSG-06 (view-once), and
// MSG-07 (ephemeral). After Phase 6.1 the domain SendText/SendMedia DTOs carry
// ReplyTo / ViewOnce / Ephemeral, so each sub-test exercises a real send and
// asserts the corresponding flag on the echoed MessageEventData.
func TestRoundTrip_Quoted(t *testing.T) {
	rig := RequireWhatsApp(t)
	require.NoError(t, rig.Start())

	secondJID, err := whatsapp.ParseJID(rig.Fixtures.SecondJID)
	require.NoError(t, err, "parse second JID")

	t.Run("reply quoting earlier message", func(t *testing.T) {
		if err := rig.Breaker.Check(); err != nil {
			t.Skipf("circuit breaker already tripped: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		// Send the anchor so we have something to quote.
		anchor, err := rig.SendText(ctx, secondJID, "anchor for quote reply")
		require.NoError(t, err, "send anchor")

		// Quoted reply via the domain interface directly — TestRig.SendText
		// has no ReplyTo parameter and intentionally stays string-only to keep
		// the rig API compact. Tests that need richer DTOs use rig.Client.
		anchorRef := whatsapp.MessageRef{Chat: secondJID, ID: anchor.ID, FromMe: true}
		reply, err := rig.Client.SendText(ctx, secondJID, whatsapp.TextSend{
			Body:    "reply to " + anchor.ID,
			ReplyTo: &anchorRef,
		})
		require.NoError(t, err, "send quoted reply")
		require.NotEmpty(t, reply.ID, "reply must return a message ID")

		data, ok := rig.WaitForMessage(secondJID.String(), func(d webhook.MessageEventData) bool {
			return d.MessageID == reply.ID
		}, 30*time.Second)
		require.True(t, ok, "webhook for reply msgID=%s not received", reply.ID)
		assert.Equal(t, anchor.ID, data.QuotedMessageID, "quoted_message_id should reference the anchor")
	})

	t.Run("view-once image", func(t *testing.T) {
		if err := rig.Breaker.Check(); err != nil {
			t.Skipf("circuit breaker already tripped: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		// View-once is a per-send flag on MediaUpload (D-09); use rig.Client
		// directly because TestRig.SendMedia keeps the surface narrow.
		res, err := rig.Client.SendMedia(ctx, secondJID, whatsapp.MediaUpload{
			Type:     whatsapp.MediaImage,
			Data:     minimalPNG,
			ViewOnce: true,
		})
		require.NoError(t, err, "send view-once image")
		require.NotEmpty(t, res.ID, "view-once send must return a message ID")

		data, ok := rig.WaitForMessage(secondJID.String(), func(d webhook.MessageEventData) bool {
			return d.MessageID == res.ID
		}, 30*time.Second)
		require.True(t, ok, "webhook for view-once msgID=%s not received", res.ID)
		assert.True(t, data.IsViewOnce, "is_view_once should be true on view-once send")
	})

	t.Run("ephemeral text", func(t *testing.T) {
		if err := rig.Breaker.Check(); err != nil {
			t.Skipf("circuit breaker already tripped: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		// Per-send ephemeral via TextSend.Ephemeral (D-10).
		res, err := rig.Client.SendText(ctx, secondJID, whatsapp.TextSend{
			Body:      "ephemeral test " + time.Now().Format(time.RFC3339),
			Ephemeral: 24 * time.Hour,
		})
		require.NoError(t, err, "send ephemeral text")
		require.NotEmpty(t, res.ID, "ephemeral send must return a message ID")

		data, ok := rig.WaitForMessage(secondJID.String(), func(d webhook.MessageEventData) bool {
			return d.MessageID == res.ID
		}, 30*time.Second)
		require.True(t, ok, "webhook for ephemeral msgID=%s not received", res.ID)
		// Some chats clear/override the per-send expiration at the recipient
		// boundary; log both fields so a future shape drift is visible without
		// flaking the suite.
		t.Logf("msgID=%s is_ephemeral=%v ephemeral_expiration=%d", data.MessageID, data.IsEphemeral, data.EphemeralExpiration)
		assert.True(t, data.IsEphemeral || data.EphemeralExpiration > 0,
			"ephemeral send should surface IsEphemeral=true or EphemeralExpiration>0 in the echoed payload")
	})
}
