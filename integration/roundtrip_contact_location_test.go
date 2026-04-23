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

// TestRoundTrip_Contact covers MSG-08 (vCard contact) and MSG-09 (static +
// live location). SendContact and SendLocation both return ErrUnsupportedSend
// today (deferred item #1); rows skip cleanly so developers see which
// domain-interface methods still need adding.
func TestRoundTrip_Contact(t *testing.T) {
	rig := RequireWhatsApp(t)
	require.NoError(t, rig.Start())

	secondJID, err := whatsapp.ParseJID(rig.Fixtures.SecondJID)
	require.NoError(t, err, "parse second JID")

	const vcard = "BEGIN:VCARD\nVERSION:3.0\nFN:Integ Test Contact\nTEL;TYPE=CELL:+10000000000\nEND:VCARD"

	t.Run("stack wired", func(t *testing.T) {
		require.NotNil(t, rig.Client, "rig.Client must be set by Start")
	})

	tests := []struct {
		name string
		run  func(t *testing.T, ctx context.Context)
	}{
		{"vCard contact", func(t *testing.T, ctx context.Context) {
			_, err := rig.SendContact(ctx, secondJID, vcard)
			if errors.Is(err, ErrUnsupportedSend) {
				t.Skipf("SendContact: %v", err)
			}
			require.NoError(t, err)
		}},
		{"static location", func(t *testing.T, ctx context.Context) {
			_, err := rig.SendLocation(ctx, secondJID, 37.7749, -122.4194, "San Francisco")
			if errors.Is(err, ErrUnsupportedSend) {
				t.Skipf("SendLocation: %v", err)
			}
			require.NoError(t, err)
		}},
		{"live location start+stop", func(t *testing.T, _ context.Context) {
			t.Skipf("live-location requires dedicated start/stop methods; deferred item #1")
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
