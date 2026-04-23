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

// TestRoundTrip_Reactions covers MSG-01 (reactions), MSG-02 (edits), and
// MSG-03 (revokes). Each row sends an anchor text message and then performs
// the follow-up operation. React/Edit/Revoke currently return
// ErrUnsupportedSend per deferred item #1; rows skip cleanly with a clear
// reason so developers see exactly which operations still need the domain
// interface extension.
func TestRoundTrip_Reactions(t *testing.T) {
	rig := RequireWhatsApp(t)
	require.NoError(t, rig.Start())

	secondJID, err := whatsapp.ParseJID(rig.Fixtures.SecondJID)
	require.NoError(t, err, "parse second JID")

	t.Run("stack wired", func(t *testing.T) {
		require.NotNil(t, rig.Client, "rig.Client must be set by Start")
	})

	tests := []struct {
		name string
		run  func(t *testing.T, ctx context.Context, anchorID string)
	}{
		{"send then react with 👍", func(t *testing.T, ctx context.Context, anchorID string) {
			err := rig.React(ctx, secondJID, anchorID, "👍")
			if errors.Is(err, ErrUnsupportedSend) {
				t.Skipf("React: %v", err)
			}
			require.NoError(t, err)
		}},
		{"send then edit", func(t *testing.T, ctx context.Context, anchorID string) {
			err := rig.Edit(ctx, secondJID, anchorID, "edited text")
			if errors.Is(err, ErrUnsupportedSend) {
				t.Skipf("Edit: %v", err)
			}
			require.NoError(t, err)
		}},
		{"send then revoke", func(t *testing.T, ctx context.Context, anchorID string) {
			err := rig.Revoke(ctx, secondJID, anchorID)
			if errors.Is(err, ErrUnsupportedSend) {
				t.Skipf("Revoke: %v", err)
			}
			require.NoError(t, err)
		}},
		{"reaction removal (empty emoji)", func(t *testing.T, ctx context.Context, anchorID string) {
			err := rig.React(ctx, secondJID, anchorID, "")
			if errors.Is(err, ErrUnsupportedSend) {
				t.Skipf("React(un-react): %v", err)
			}
			require.NoError(t, err)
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

			res, err := rig.SendText(ctx, secondJID, "anchor for "+tc.name)
			require.NoError(t, err, "send anchor")
			tc.run(t, ctx, res.ID)
		})
	}
}
