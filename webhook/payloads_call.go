package webhook

import "time"

// CallEventData carries call lifecycle details for call.* events.
//
// JSON tags are stable (additive-only).
type CallEventData struct {
	CallID    string    `json:"call_id"`
	ChatJID   string    `json:"chat_jid"`
	CallerJID string    `json:"caller_jid"`
	Timestamp time.Time `json:"timestamp"`
	Type      string    `json:"type"`             // "offer"|"accept"|"terminate"|"reject"|"offer_notice"|"relay_latency"
	Reason    string    `json:"reason,omitempty"` // populated on terminate
}

type CallOfferPayload        = CallEventData
type CallAcceptPayload       = CallEventData
type CallTerminatePayload    = CallEventData
type CallRejectPayload       = CallEventData
type CallOfferNoticePayload  = CallEventData
type CallRelayLatencyPayload = CallEventData
