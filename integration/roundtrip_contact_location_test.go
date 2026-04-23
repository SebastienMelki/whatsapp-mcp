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

// TestRoundTrip_Contact covers MSG-08 (vCard contact) and MSG-09 (static
// location). After Phase 6.1 both senders are part of the domain
// WhatsAppClient interface; the test sends real payloads and asserts the
// echoed message.received webhook carries the matching MessageID and
// category-specific fields (vcard_content / location_lat / location_lng).
//
// Live-location remains a deferred item (no domain helper for start/stop).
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
			res, err := rig.SendContact(ctx, secondJID, vcard)
			require.NoError(t, err, "rig.SendContact")
			require.NotEmpty(t, res.ID, "contact send must return a message ID")

			data, ok := rig.WaitForMessage(secondJID.String(), func(d webhook.MessageEventData) bool {
				return d.MessageID == res.ID
			}, 30*time.Second)
			require.True(t, ok, "webhook for contact msgID=%s not received", res.ID)
			assert.NotEmpty(t, data.VCardContent, "vcard_content should be populated for contact send")
		}},
		{"static location", func(t *testing.T, ctx context.Context) {
			res, err := rig.SendLocation(ctx, secondJID, 37.7749, -122.4194, "San Francisco")
			require.NoError(t, err, "rig.SendLocation")
			require.NotEmpty(t, res.ID, "location send must return a message ID")

			data, ok := rig.WaitForMessage(secondJID.String(), func(d webhook.MessageEventData) bool {
				return d.MessageID == res.ID
			}, 30*time.Second)
			require.True(t, ok, "webhook for location msgID=%s not received", res.ID)
			assert.InDelta(t, 37.7749, data.LocationLat, 0.0001, "location_lat should round-trip")
			assert.InDelta(t, -122.4194, data.LocationLng, 0.0001, "location_lng should round-trip")
		}},
		{"live location start+stop", func(t *testing.T, _ context.Context) {
			t.Skipf("live-location requires dedicated start/stop methods on the domain interface; not in 6.1 scope")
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
