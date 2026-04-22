package whatsapp_test

import (
	"testing"
	"time"

	"whatsapp-mcp/whatsapp"
	"whatsapp-mcp/whatsapp/whatsapptest"

	"github.com/stretchr/testify/require"
)

// TestHandleBlocklist drives a BlocklistUpdate carrying two changes (block +
// unblock) through the domain dispatcher and asserts exactly one
// blocklist.updated webhook is emitted with a BlocklistWebhookPayload carrying
// both JID/action pairs verbatim. Webhook-only (EVENT-07) — no storage writes.
func TestHandleBlocklist(t *testing.T) {
	const (
		blockedJID   = "5551234567@s.whatsapp.net"
		unblockedJID = "5559876543@s.whatsapp.net"
	)
	ts := time.Unix(1_700_800_000, 0).UTC()

	_, mock, _, webhooks := newTestBench(t)

	mock.Emit(whatsapptest.NewBlocklistUpdate([]whatsapp.BlocklistChange{
		{JID: whatsapp.MustParseJID(blockedJID), Action: "block"},
		{JID: whatsapp.MustParseJID(unblockedJID), Action: "unblock"},
	}, ts))

	emitted := webhooks.Emitted()
	require.Len(t, emitted, 1, "expected exactly one EmitEvent call")
	require.Equal(t, "blocklist.updated", emitted[0].EventType)

	payload, ok := emitted[0].Payload.(whatsapp.BlocklistWebhookPayload)
	require.True(t, ok, "payload must be whatsapp.BlocklistWebhookPayload, got %T", emitted[0].Payload)
	require.Equal(t, "blocklist_updated", payload.EventKind)
	require.Equal(t, ts.Unix(), payload.Timestamp.Unix())
	require.Len(t, payload.BlocklistChanges, 2)
	require.Equal(t, blockedJID, payload.BlocklistChanges[0].JID)
	require.Equal(t, "block", payload.BlocklistChanges[0].Action)
	require.Equal(t, unblockedJID, payload.BlocklistChanges[1].JID)
	require.Equal(t, "unblock", payload.BlocklistChanges[1].Action)
}

// TestHandleIdentity drives an IdentityChange through the domain dispatcher
// and asserts exactly one account.identity_changed webhook is emitted with the
// JID + implicit flag forwarded verbatim. T-05-18: no identity key material
// appears on the wire — only JID + implicit boolean.
func TestHandleIdentity(t *testing.T) {
	const jid = "5551112222@s.whatsapp.net"
	ts := time.Unix(1_700_800_100, 0).UTC()

	_, mock, _, webhooks := newTestBench(t)

	mock.Emit(whatsapptest.NewIdentityChange(jid, true, ts))

	emitted := webhooks.Emitted()
	require.Len(t, emitted, 1, "expected exactly one EmitEvent call")
	require.Equal(t, "account.identity_changed", emitted[0].EventType)

	payload, ok := emitted[0].Payload.(whatsapp.AccountWebhookPayload)
	require.True(t, ok, "payload must be whatsapp.AccountWebhookPayload, got %T", emitted[0].Payload)
	require.Equal(t, jid, payload.JID)
	require.Equal(t, "identity_changed", payload.EventKind)
	require.True(t, payload.Implicit, "implicit flag forwarded verbatim")
	require.Equal(t, ts.Unix(), payload.Timestamp.Unix())
	require.Empty(t, payload.Changed, "identity payload must not populate Changed")
}

// TestHandlePrivacy drives a PrivacySettingsChange through the domain
// dispatcher and asserts exactly one account.privacy_updated webhook is
// emitted with the Changed map forwarded verbatim.
func TestHandlePrivacy(t *testing.T) {
	ts := time.Unix(1_700_800_200, 0).UTC()
	changed := map[string]string{
		"last_seen": "contacts",
		"profile":   "contacts",
	}

	_, mock, _, webhooks := newTestBench(t)

	mock.Emit(whatsapptest.NewPrivacyChange(changed, ts))

	emitted := webhooks.Emitted()
	require.Len(t, emitted, 1, "expected exactly one EmitEvent call")
	require.Equal(t, "account.privacy_updated", emitted[0].EventType)

	payload, ok := emitted[0].Payload.(whatsapp.AccountWebhookPayload)
	require.True(t, ok, "payload must be whatsapp.AccountWebhookPayload, got %T", emitted[0].Payload)
	require.Equal(t, "privacy_updated", payload.EventKind)
	require.Equal(t, ts.Unix(), payload.Timestamp.Unix())
	require.Equal(t, "contacts", payload.Changed["last_seen"])
	require.Equal(t, "contacts", payload.Changed["profile"])
	require.Empty(t, payload.JID, "privacy payload omits JID")
}

// TestHandleNewsletter covers all four NewsletterEvent sub-kinds (EVENT-09,
// D-09 stub-and-route). Each routes to the single newsletter.received
// EventType with the EventKind discriminator forwarded verbatim.
func TestHandleNewsletter(t *testing.T) {
	const newsletterJID = "111222333@newsletter"
	ts := time.Unix(1_700_800_300, 0).UTC()

	tests := []struct {
		name      string
		eventKind string
	}{
		{"join routes to newsletter.received", "join"},
		{"leave routes to newsletter.received", "leave"},
		{"mute_change routes to newsletter.received", "mute_change"},
		{"live_update routes to newsletter.received", "live_update"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, mock, _, webhooks := newTestBench(t)

			mock.Emit(whatsapptest.NewNewsletterEvent(newsletterJID, tt.eventKind, ts))

			emitted := webhooks.Emitted()
			require.Len(t, emitted, 1, "expected exactly one EmitEvent call")
			require.Equal(t, "newsletter.received", emitted[0].EventType)

			payload, ok := emitted[0].Payload.(whatsapp.NewsletterWebhookPayload)
			require.True(t, ok, "payload must be whatsapp.NewsletterWebhookPayload, got %T", emitted[0].Payload)
			require.Equal(t, newsletterJID, payload.NewsletterJID)
			require.Equal(t, tt.eventKind, payload.EventKind)
			require.Equal(t, ts.Unix(), payload.Timestamp.Unix())
		})
	}
}
