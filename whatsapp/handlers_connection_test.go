package whatsapp_test

import (
	"testing"
	"time"

	"whatsapp-mcp/whatsapp"
	"whatsapp-mcp/whatsapp/whatsapptest"

	"github.com/stretchr/testify/require"
)

// TestHandleConnection drives a ConnectionEvent for each of the 12 Kind values
// through the domain dispatcher and asserts:
//   - ConnectionState() reflects the Kind just observed (EVENT-10: MCP-visible
//     degradation surface).
//   - exactly one connection.* webhook is emitted with the matching EventType
//     string.
//
// Table-driven; one subtest per Kind covering the full EVENT-04 catalog.
func TestHandleConnection(t *testing.T) {
	tests := []struct {
		kind      string
		eventType string
	}{
		{"connected", "connection.connected"},
		{"disconnected", "connection.disconnected"},
		{"logged_out", "connection.logged_out"},
		{"temp_banned", "connection.temp_banned"},
		{"stream_replaced", "connection.stream_replaced"},
		{"stream_error", "connection.stream_error"},
		{"connect_failure", "connection.connect_failure"},
		{"keepalive_timeout", "connection.keepalive_timeout"},
		{"keepalive_restored", "connection.keepalive_restored"},
		{"client_outdated", "connection.client_outdated"},
		{"paired", "connection.paired"},
		{"manual_reconnect_needed", "connection.manual_reconnect_needed"},
	}

	for _, tt := range tests {
		t.Run(tt.kind, func(t *testing.T) {
			client, mock, _, webhooks := newTestBench(t)
			ts := time.Unix(1_700_900_000, 0).UTC()

			mock.Emit(whatsapptest.NewConnectionEvent(tt.kind, "", "", ts))

			kind, _, _ := client.ConnectionState()
			require.Equal(t, tt.kind, kind, "ConnectionState must reflect last-observed Kind")

			emitted := webhooks.Emitted()
			require.Len(t, emitted, 1, "expected exactly one EmitEvent call")
			require.Equal(t, tt.eventType, emitted[0].EventType)

			payload, ok := emitted[0].Payload.(whatsapp.ConnectionWebhookPayload)
			require.True(t, ok, "payload must be whatsapp.ConnectionWebhookPayload, got %T", emitted[0].Payload)
			require.Equal(t, tt.kind, payload.Kind)
			require.Equal(t, ts.Unix(), payload.Timestamp.Unix())
		})
	}
}

// TestTempBanExposesBanCode pins the EVENT-10 contract: a temp_banned
// ConnectionEvent must (a) populate ConnectionState() with BanCode + BanExpires
// so MCP callers can surface the degradation without subscribing to webhooks,
// and (b) forward both fields verbatim on the connection.temp_banned webhook
// payload.
func TestTempBanExposesBanCode(t *testing.T) {
	client, mock, _, webhooks := newTestBench(t)

	ts := time.Unix(1_700_900_500, 0).UTC()
	banExpires := ts.Add(24 * time.Hour)

	evt := whatsapptest.NewConnectionEvent("temp_banned", "", "", ts)
	evt.BanCode = 5
	evt.BanExpires = banExpires
	mock.Emit(evt)

	kind, banCode, gotExpires := client.ConnectionState()
	require.Equal(t, "temp_banned", kind)
	require.Equal(t, 5, banCode, "EVENT-10: BanCode must surface on ConnectionState()")
	require.Equal(t, banExpires.Unix(), gotExpires.Unix(), "EVENT-10: BanExpires must surface on ConnectionState()")

	emitted := webhooks.Emitted()
	require.Len(t, emitted, 1)
	require.Equal(t, "connection.temp_banned", emitted[0].EventType)

	payload, ok := emitted[0].Payload.(whatsapp.ConnectionWebhookPayload)
	require.True(t, ok, "payload must be whatsapp.ConnectionWebhookPayload, got %T", emitted[0].Payload)
	require.Equal(t, 5, payload.BanCode, "EVENT-10: BanCode on webhook payload")
	require.Equal(t, banExpires.Unix(), payload.BanExpires.Unix(), "EVENT-10: BanExpires on webhook payload")
}
