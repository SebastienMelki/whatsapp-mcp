//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"
	"time"

	"whatsapp-mcp/whatsapp"

	"github.com/stretchr/testify/require"
)

// TestRoundTrip_Polls covers MSG-04 (poll creation + voting). Poll creation
// currently returns ErrUnsupportedSend (deferred item #1); voting from the
// second device is a manual-assist step (RESEARCH §Manual-assist) because
// the suite has no programmatic handle to the recipient account.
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
			_, err := rig.SendPollCreate(ctx, secondJID, "integ poll?", []string{"yes", "no"})
			if errors.Is(err, ErrUnsupportedSend) {
				t.Skipf("SendPollCreate: %v", err)
			}
			require.NoError(t, err)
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
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			tc.run(t, ctx)
		})
	}
}
