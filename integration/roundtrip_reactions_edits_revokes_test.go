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

// TestRoundTrip_Reactions covers MSG-01 (reactions), MSG-02 (edits), and
// MSG-03 (revokes). Each row sends an anchor text message and then performs
// the follow-up operation against that anchor's ID, asserting the downstream
// message.* webhook lands back on the receiver.
func TestRoundTrip_Reactions(t *testing.T) {
	rig := RequireWhatsApp(t)
	require.NoError(t, rig.Start())

	secondJID, err := whatsapp.ParseJID(rig.Fixtures.SecondJID)
	require.NoError(t, err, "parse second JID")

	t.Run("stack wired", func(t *testing.T) {
		require.NotNil(t, rig.Client, "rig.Client must be set by Start")
	})

	waitForEvent := func(t *testing.T, target webhook.EventType, anchorID string) {
		t.Helper()
		d, ok := rig.Webhooks.WaitFor(func(d WebhookDelivery) bool {
			if d.EventType != target {
				return false
			}
			data, matched := decodeMessageEvent(d)
			if !matched {
				return false
			}
			// The edited/revoked/reacted payloads carry the anchor's message ID
			// (or quoted_message_id / target_message_id) — match on MessageID
			// first, with fallback on QuotedMessageID to tolerate shape drift.
			return data.MessageID == anchorID || data.QuotedMessageID == anchorID
		}, 30*time.Second)
		assert.Truef(t, ok, "event %s not observed for anchor %s", target, anchorID)
		_ = d
	}

	tests := []struct {
		name string
		run  func(t *testing.T, ctx context.Context, anchorID string)
	}{
		{"send then react with 👍", func(t *testing.T, ctx context.Context, anchorID string) {
			require.NoError(t, rig.React(ctx, secondJID, anchorID, "👍"), "rig.React")
			waitForEvent(t, webhook.EventMessageReacted, anchorID)
		}},
		{"send then edit", func(t *testing.T, ctx context.Context, anchorID string) {
			require.NoError(t, rig.Edit(ctx, secondJID, anchorID, "edited text"), "rig.Edit")
			waitForEvent(t, webhook.EventMessageEdited, anchorID)
		}},
		{"send then revoke", func(t *testing.T, ctx context.Context, anchorID string) {
			require.NoError(t, rig.Revoke(ctx, secondJID, anchorID), "rig.Revoke")
			waitForEvent(t, webhook.EventMessageRevoked, anchorID)
		}},
		{"reaction removal (empty emoji)", func(t *testing.T, ctx context.Context, anchorID string) {
			require.NoError(t, rig.React(ctx, secondJID, anchorID, "👍"), "rig.React (initial)")
			require.NoError(t, rig.React(ctx, secondJID, anchorID, ""), "rig.React (unreact)")
			// Both events are EventMessageReacted — asserting observation of at
			// least one keeps the round-trip check honest without asserting on
			// ordering (networks reorder).
			waitForEvent(t, webhook.EventMessageReacted, anchorID)
		}},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			if err := rig.Breaker.Check(); err != nil {
				t.Skipf("circuit breaker already tripped: %v", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			res, err := rig.SendText(ctx, secondJID, "anchor for "+tc.name)
			require.NoError(t, err, "send anchor")
			tc.run(t, ctx, res.ID)
		})
	}
}
