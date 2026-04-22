package whatsapp_test

import (
	"context"
	"testing"
	"time"

	"whatsapp-mcp/whatsapp"
	"whatsapp-mcp/whatsapp/whatsapptest"

	"github.com/stretchr/testify/require"

	_ "modernc.org/sqlite"
)

// TestHandleCall exercises every call event Type branch that maps to a
// call.* webhook (offer / accept / terminate / reject / offer_notice /
// relay_latency). Each case asserts:
//  1. A call_log row is persisted via SaveCallEvent, readable by ListCallLog
//     with matching CallID / ChatJID / CallerJID / EventType / Reason.
//  2. Exactly one webhook is emitted with the matching "call.<type>"
//     EventType and a CallWebhookPayload whose fields round-trip verbatim.
func TestHandleCall(t *testing.T) {
	const (
		chatJID   = "5551234@s.whatsapp.net"
		callerJID = "5559876@s.whatsapp.net"
	)
	ts := time.Unix(1_700_600_000, 0).UTC()

	tests := []struct {
		name          string
		callID        string
		typ           string
		reason        string
		wantEventType string
	}{
		{"offer emits call.offer", "CALL_OFFER_1", "offer", "", "call.offer"},
		{"accept emits call.accept", "CALL_ACCEPT_1", "accept", "", "call.accept"},
		{"terminate emits call.terminate with reason", "CALL_TERM_1", "terminate", "timeout", "call.terminate"},
		{"reject emits call.reject", "CALL_REJECT_1", "reject", "", "call.reject"},
		{"offer_notice emits call.offer_notice", "CALL_NOTICE_1", "offer_notice", "", "call.offer_notice"},
		{"relay_latency emits call.relay_latency", "CALL_RELAY_1", "relay_latency", "", "call.relay_latency"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, mock, repo, webhooks := newTestBench(t)
			ctx := context.Background()

			mock.Emit(whatsapptest.NewCallEvent(tt.callID, chatJID, callerJID, tt.typ, tt.reason, ts))

			// Persistence: exactly one row in call_log for this chat matching the event.
			rows, err := repo.ListCallLog(ctx, chatJID, 10)
			require.NoError(t, err, "ListCallLog")
			require.Len(t, rows, 1, "one row expected per call event")
			require.Equal(t, tt.callID, rows[0].CallID)
			require.Equal(t, chatJID, rows[0].ChatJID)
			require.Equal(t, callerJID, rows[0].CallerJID)
			require.Equal(t, tt.typ, rows[0].EventType)
			require.Equal(t, tt.reason, rows[0].Reason)
			require.Equal(t, ts.Unix(), rows[0].Timestamp.Unix())

			// Webhook emission: exactly one call.* event with the expected payload.
			emitted := webhooks.Emitted()
			require.Len(t, emitted, 1, "expected exactly one EmitEvent call")
			require.Equal(t, tt.wantEventType, emitted[0].EventType)

			payload, ok := emitted[0].Payload.(whatsapp.CallWebhookPayload)
			require.True(t, ok, "payload must be whatsapp.CallWebhookPayload, got %T", emitted[0].Payload)
			require.Equal(t, tt.callID, payload.CallID)
			require.Equal(t, chatJID, payload.ChatJID)
			require.Equal(t, callerJID, payload.CallerJID)
			require.Equal(t, tt.typ, payload.Type)
			require.Equal(t, tt.reason, payload.Reason)
			require.Equal(t, ts.Unix(), payload.Timestamp.Unix())
		})
	}
}

// TestCallLogUpsert verifies that subsequent call events sharing the same
// CallID (state transition offer -> terminate) overwrite the prior row
// rather than duplicate it — the UPSERT ON CONFLICT(call_id) DO UPDATE SET
// contract in storage/messaging/sql/queries/call_log.sql.
func TestCallLogUpsert(t *testing.T) {
	const (
		chatJID   = "5551234@s.whatsapp.net"
		callerJID = "5559876@s.whatsapp.net"
		callID    = "CALL_UPSERT_1"
	)
	tsOffer := time.Unix(1_700_700_000, 0).UTC()
	tsTerminate := time.Unix(1_700_700_030, 0).UTC()

	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	// offer first
	mock.Emit(whatsapptest.NewCallEvent(callID, chatJID, callerJID, "offer", "", tsOffer))
	// then terminate on same call_id — must upsert the same row.
	mock.Emit(whatsapptest.NewCallEvent(callID, chatJID, callerJID, "terminate", "timeout", tsTerminate))

	rows, err := repo.ListCallLog(ctx, chatJID, 10)
	require.NoError(t, err, "ListCallLog")
	require.Len(t, rows, 1, "state transition for same call_id must UPSERT, not duplicate")
	require.Equal(t, callID, rows[0].CallID)
	require.Equal(t, "terminate", rows[0].EventType, "latest event_type wins")
	require.Equal(t, "timeout", rows[0].Reason, "latest reason wins")
	require.Equal(t, tsTerminate.Unix(), rows[0].Timestamp.Unix(), "latest timestamp wins")
}
