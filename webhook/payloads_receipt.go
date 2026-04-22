package webhook

import "time"

// ReceiptEventData carries receipt details inside WebhookPayload.Data for
// receipt.* events.
//
// JSON tags are stable (additive-only). Renaming or removing a field is a
// breaking change and requires a new EventType (e.g. "receipt.read.v2").
type ReceiptEventData struct {
	ChatJID    string    `json:"chat_jid"`
	SenderJID  string    `json:"sender_jid"`
	MessageIDs []string  `json:"message_ids"`
	Timestamp  time.Time `json:"timestamp"`
	Type       string    `json:"type"` // "delivered" | "read" | "played" | "read-self"
}

// ReceiptDeliveredPayload is delivered on EventReceiptDelivered.
type ReceiptDeliveredPayload = ReceiptEventData

// ReceiptReadPayload is delivered on EventReceiptRead.
type ReceiptReadPayload = ReceiptEventData

// ReceiptPlayedPayload is delivered on EventReceiptPlayed.
type ReceiptPlayedPayload = ReceiptEventData
