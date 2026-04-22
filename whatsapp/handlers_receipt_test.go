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

// TestHandleReceipt exercises every ReceiptType branch the adapter forwards
// to the domain (delivered/read/played/read-self) plus the multi-ID fan-out
// where a single whatsmeow receipt covers multiple MessageIDs.
//
// Contract verified per row:
//  1. For each MessageID in the incoming event, exactly one receipts row is
//     persisted keyed by (message_id, recipient_jid, receipt_type).
//  2. delivered/read/played emit a single webhook carrying the full MessageIDs
//     slice with the matching "receipt.<type>" EventType string.
//  3. read-self persists rows but emits no webhook (log-only per D-08-style
//     noise-floor decision).
func TestHandleReceipt(t *testing.T) {
	const (
		chatJID   = "5551234@s.whatsapp.net"
		senderJID = "5559876@s.whatsapp.net"
	)

	tests := []struct {
		name             string
		receiptType      string
		messageIDs       []string
		wantEventType    string // empty means no webhook expected
		wantEmitCount    int
		wantReceiptRows  int // per-message-id count (1 row per id)
	}{
		{
			name:            "delivered emits receipt.delivered",
			receiptType:     "delivered",
			messageIDs:      []string{"MSG_DELIVERED_1"},
			wantEventType:   "receipt.delivered",
			wantEmitCount:   1,
			wantReceiptRows: 1,
		},
		{
			name:            "read emits receipt.read",
			receiptType:     "read",
			messageIDs:      []string{"MSG_READ_1"},
			wantEventType:   "receipt.read",
			wantEmitCount:   1,
			wantReceiptRows: 1,
		},
		{
			name:            "played emits receipt.played",
			receiptType:     "played",
			messageIDs:      []string{"MSG_PLAYED_1"},
			wantEventType:   "receipt.played",
			wantEmitCount:   1,
			wantReceiptRows: 1,
		},
		{
			name:            "read-self persists but skips webhook",
			receiptType:     "read-self",
			messageIDs:      []string{"MSG_READSELF_1"},
			wantEventType:   "",
			wantEmitCount:   0,
			wantReceiptRows: 1,
		},
		{
			name:            "multi-id fan-out produces one row per id and one emit",
			receiptType:     "read",
			messageIDs:      []string{"MSG_MULTI_1", "MSG_MULTI_2", "MSG_MULTI_3"},
			wantEventType:   "receipt.read",
			wantEmitCount:   1,
			wantReceiptRows: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, mock, repo, webhooks := newTestBench(t)
			ctx := context.Background()

			ts := time.Unix(1_700_000_500, 0).UTC()
			mock.Emit(whatsapptest.NewReceiptUpdate(chatJID, senderJID, tt.messageIDs, tt.receiptType, ts))

			// One row per MessageID persisted under the expected receipt_type.
			for _, msgID := range tt.messageIDs {
				rows, err := repo.GetReceiptsForMessage(ctx, msgID)
				require.NoError(t, err, "GetReceiptsForMessage(%s)", msgID)
				require.Len(t, rows, tt.wantReceiptRows, "receipt rows for %s", msgID)
				require.Equal(t, msgID, rows[0].MessageID)
				require.Equal(t, chatJID, rows[0].ChatJID)
				require.Equal(t, senderJID, rows[0].RecipientJID)
				require.Equal(t, tt.receiptType, rows[0].ReceiptType)
				require.Equal(t, ts.Unix(), rows[0].ReceivedAt.Unix())
			}

			// Webhook emission: one Emit call per receipt event (not per ID).
			emitted := webhooks.Emitted()
			require.Len(t, emitted, tt.wantEmitCount, "unexpected EmitEvent count")

			if tt.wantEventType == "" {
				return
			}
			require.Equal(t, tt.wantEventType, emitted[0].EventType)
			payload, ok := emitted[0].Payload.(whatsapp.ReceiptWebhookPayload)
			require.True(t, ok, "payload must be whatsapp.ReceiptWebhookPayload, got %T", emitted[0].Payload)
			require.Equal(t, chatJID, payload.ChatJID)
			require.Equal(t, senderJID, payload.SenderJID)
			require.Equal(t, tt.messageIDs, payload.MessageIDs, "multi-id fan-out must carry full slice")
			require.Equal(t, tt.receiptType, payload.Type)
			require.Equal(t, ts.Unix(), payload.Timestamp.Unix())
		})
	}
}
