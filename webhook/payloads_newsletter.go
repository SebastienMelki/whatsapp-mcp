package webhook

import "time"

// NewsletterEventData carries newsletter event details for newsletter.*
// events. Per D-09, newsletter handling is deliberately minimal — adapter
// emits a single stub-and-route shape regardless of whatsmeow sub-event kind.
//
// JSON tags are stable (additive-only).
type NewsletterEventData struct {
	NewsletterJID string    `json:"newsletter_jid"`
	Timestamp     time.Time `json:"timestamp"`
	EventKind     string    `json:"event_kind"` // "join"|"leave"|"mute_change"|"live_update"|...
}

type NewsletterReceivedPayload = NewsletterEventData
