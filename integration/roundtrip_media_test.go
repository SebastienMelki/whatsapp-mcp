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

// TestRoundTrip_Media covers MSG-11: every media sub-type round-tripped to
// the second JID. The domain WhatsAppClient interface does not yet expose
// media-send (Phase 6 deferred item #1 — see
// .planning/phases/06-integration-suite-docs-overhaul/deferred-items.md), so
// each sub-type t.Skipf with ErrUnsupportedSend surfaced. When the interface
// lands, flip the skip into a real send + WaitForMessage assertion on
// data.MessageType / data.MediaMetadata.
func TestRoundTrip_Media(t *testing.T) {
	rig := RequireWhatsApp(t)
	require.NoError(t, rig.Start())

	secondJID, err := whatsapp.ParseJID(rig.Fixtures.SecondJID)
	require.NoError(t, err, "parse second JID")

	t.Run("stack wired", func(t *testing.T) {
		require.NotNil(t, rig.Client, "rig.Client must be set by Start")
	})

	tests := []struct {
		name      string
		mediaType string
	}{
		{"image/png", "image/png"},
		{"image/jpeg", "image/jpeg"},
		{"video/mp4", "video/mp4"},
		{"audio/ogg", "audio/ogg"},
		{"document/pdf", "application/pdf"},
		{"sticker", "sticker"},
		{"ptv (video note)", "ptv"},
		{"lottie sticker", "lottie"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			if err := rig.Breaker.Check(); err != nil {
				t.Skipf("circuit breaker already tripped: %v", err)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			// Placeholder payload — real media bytes will land alongside the
			// domain-interface extension (deferred item #1).
			_, err := rig.SendMedia(ctx, secondJID, tc.mediaType, []byte{0x00}, "integ caption")
			if errors.Is(err, ErrUnsupportedSend) {
				t.Skipf("%s: %v", tc.name, err)
			}
			require.NoError(t, err, "send media")
		})
	}
}
