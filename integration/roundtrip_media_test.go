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

// minimalPNG is a 1x1 transparent PNG used as the fixture payload for media
// round-trip tests. Real fixtures live in the operator's local fixtures file;
// this byte-literal keeps the test self-contained and deterministic.
var minimalPNG = []byte{
	0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
	0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
	0x89, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9C, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0D, 0x0A, 0x2D, 0xB4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE,
	0x42, 0x60, 0x82,
}

// TestRoundTrip_Media covers MSG-11: every media sub-type round-tripped to
// the second JID. After Phase 6.1 the domain WhatsAppClient interface exposes
// SendMedia for every category; the test sends real bytes and asserts the
// echoed message.received webhook carries the matching MessageID and a
// non-empty MessageType.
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
		mediaType string // value passed to TestRig.SendMedia (image/video/audio/document/sticker)
	}{
		{"image", "image"},
		{"video", "video"},
		{"audio", "audio"},
		{"document", "document"},
		{"sticker", "sticker"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			if err := rig.Breaker.Check(); err != nil {
				t.Skipf("circuit breaker already tripped: %v", err)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			// Use the minimal PNG fixture for every media-type body; the
			// adapter's protobuf shaping is what we exercise here, not the
			// MIME-specific decode path on the recipient.
			res, err := rig.SendMedia(ctx, secondJID, tc.mediaType, minimalPNG, "integ caption")
			require.NoError(t, err, "rig.SendMedia(%s)", tc.mediaType)
			require.NotEmpty(t, res.ID, "send must return a message ID")

			data, ok := rig.WaitForMessage(secondJID.String(), func(d webhook.MessageEventData) bool {
				return d.MessageID == res.ID
			}, 30*time.Second)
			require.True(t, ok, "message webhook for msgID=%s not received within 30s", res.ID)
			assert.Equal(t, res.ID, data.MessageID)
			assert.NotEmpty(t, data.MessageType, "media message must carry MessageType")
		})
	}
}
