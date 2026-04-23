//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"whatsapp-mcp/webhook"
	"whatsapp-mcp/whatsapp"

	"github.com/stretchr/testify/require"
)

// TestRoundTrip_Text exercises MSG-1: send a text message from the primary
// account to the developer-supplied second JID and assert the corresponding
// message.received (or message.sent) webhook echoes the text back.
//
// Each table row re-checks the circuit breaker before sending so a mid-run
// ban-signal aborts remaining rows instead of burning the send budget.
func TestRoundTrip_Text(t *testing.T) {
	rig := RequireWhatsApp(t)
	require.NoError(t, rig.Start())

	secondJID, err := whatsapp.ParseJID(rig.Fixtures.SecondJID)
	require.NoError(t, err, "parse second JID")

	// Smoke: confirm Start wired the full stack before the table drains
	// the send budget. Independent subtest so the failure mode ("stack not
	// wired") is distinguishable from "first send failed".
	t.Run("stack wired", func(t *testing.T) {
		require.NotNil(t, rig.Client, "rig.Client must be set by Start")
		require.NotNil(t, rig.Manager, "rig.Manager must be set by Start")
		require.NotNil(t, rig.Webhooks, "rig.Webhooks must be set by RequireWhatsApp")
	})

	tests := []struct {
		name string
		text string
	}{
		{"simple text", "hello from wamcp integ"},
		{"long text (4KB)", strings.Repeat("A", 4096)},
		{"emoji-only", "🎉🚀✨"},
		{"multi-line with newlines", "line 1\nline 2\nline 3"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			if err := rig.Breaker.Check(); err != nil {
				t.Skipf("circuit breaker already tripped: %v", err)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			res, err := rig.SendText(ctx, secondJID, tc.text)
			require.NoError(t, err, "send text")
			require.NotEmpty(t, res.ID, "send must return a message ID")

			data, ok := rig.WaitForMessage("", func(d webhook.MessageEventData) bool {
				return d.MessageID == res.ID
			}, 30*time.Second)
			require.True(t, ok, "webhook for msgID=%s not received within 30s", res.ID)
			require.Equal(t, res.ID, data.MessageID)
			require.Equal(t, tc.text, data.Text, "echoed text must match sent text")
		})
	}
}
