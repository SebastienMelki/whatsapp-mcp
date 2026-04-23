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

// TestRoundTrip_Polls covers MSG-04 (poll creation + voting). Poll creation
// now executes a real send through the domain WhatsAppClient.SendPollCreate
// and asserts the corresponding poll.created webhook lands. Voting still
// requires a manual-assist step from the second device (the suite has no
// programmatic handle to the recipient account).
func TestRoundTrip_Polls(t *testing.T) {
	rig := RequireWhatsApp(t)
	require.NoError(t, rig.Start())

	secondJID, err := whatsapp.ParseJID(rig.Fixtures.SecondJID)
	require.NoError(t, err, "parse second JID")

	t.Run("stack wired", func(t *testing.T) {
		require.NotNil(t, rig.Client, "rig.Client must be set by Start")
	})

	tests := []struct {
		name string
		run  func(t *testing.T, ctx context.Context)
	}{
		{"create 2-option poll", func(t *testing.T, ctx context.Context) {
			res, err := rig.SendPollCreate(ctx, secondJID, "integ poll?", []string{"yes", "no"})
			require.NoError(t, err, "rig.SendPollCreate")
			require.NotEmpty(t, res.ID, "poll create must return a message ID")

			d, ok := rig.Webhooks.WaitFor(func(d WebhookDelivery) bool {
				return d.EventType == webhook.EventPollCreated
			}, 30*time.Second)
			assert.True(t, ok, "poll.created webhook not observed within 30s")
			_ = d
		}},
		{"vote on own poll", func(t *testing.T, _ context.Context) {
			t.Skipf("requires manual vote from %s; see integration/README.md §Manual-assist", rig.Fixtures.SecondJID)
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
			tc.run(t, ctx)
		})
	}
}
