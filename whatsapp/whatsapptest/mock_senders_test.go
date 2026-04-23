package whatsapptest

import (
	"context"
	"testing"
	"time"

	"whatsapp-mcp/whatsapp"

	"github.com/stretchr/testify/require"
)

// TestMockSenders_CaptureAndDelegate verifies that every new sender method
// added in Phase 6.1 (D-01..D-04, D-08) records its arguments on the LastXxx
// capture field and delegates to the corresponding XxxFn override when set.
// The compile-time interface assertion in mock.go (var _ whatsapp.WhatsAppClient ...)
// guards the method-set shape; this test asserts the per-method capture +
// delegation contract that downstream tests rely on.
func TestMockSenders_CaptureAndDelegate(t *testing.T) {
	ctx := context.Background()
	chat := whatsapp.MustParseJID("5551@s.whatsapp.net")
	target := whatsapp.MessageRef{Chat: chat, ID: "MSG_ID", FromMe: true}

	t.Run("SendText captures TextSend and delegates", func(t *testing.T) {
		m := &MockWhatsAppClient{}
		var seen whatsapp.TextSend
		m.SendTextFn = func(_ context.Context, _ whatsapp.JID, msg whatsapp.TextSend) (whatsapp.SendResult, error) {
			seen = msg
			return whatsapp.SendResult{ID: "T1"}, nil
		}
		send := whatsapp.TextSend{Body: "hi", Ephemeral: 7 * time.Second}
		res, err := m.SendText(ctx, chat, send)
		require.NoError(t, err)
		require.Equal(t, "T1", res.ID)
		require.Equal(t, send, seen)
		require.NotNil(t, m.LastSendText)
		require.Equal(t, send, *m.LastSendText)
	})

	t.Run("SendMedia captures MediaUpload", func(t *testing.T) {
		m := &MockWhatsAppClient{}
		up := whatsapp.MediaUpload{Type: whatsapp.MediaImage, Data: []byte("png"), MIME: "image/png", Caption: "cap"}
		_, err := m.SendMedia(ctx, chat, up)
		require.NoError(t, err)
		require.NotNil(t, m.LastSendMedia)
		require.Equal(t, "cap", m.LastSendMedia.Caption)
		require.Equal(t, whatsapp.MediaImage, m.LastSendMedia.Type)
	})

	t.Run("React captures target + emoji", func(t *testing.T) {
		m := &MockWhatsAppClient{}
		_, err := m.React(ctx, target, "👍")
		require.NoError(t, err)
		require.NotNil(t, m.LastReactTarget)
		require.Equal(t, target, *m.LastReactTarget)
		require.Equal(t, "👍", m.LastReactEmoji)
	})

	t.Run("Edit captures target + new text", func(t *testing.T) {
		m := &MockWhatsAppClient{}
		_, err := m.Edit(ctx, target, "edited")
		require.NoError(t, err)
		require.NotNil(t, m.LastEditTarget)
		require.Equal(t, target, *m.LastEditTarget)
		require.Equal(t, "edited", m.LastEditText)
	})

	t.Run("Revoke captures target", func(t *testing.T) {
		m := &MockWhatsAppClient{}
		_, err := m.Revoke(ctx, target)
		require.NoError(t, err)
		require.NotNil(t, m.LastRevokeTarget)
		require.Equal(t, target, *m.LastRevokeTarget)
	})

	t.Run("SendPollCreate captures PollCreate", func(t *testing.T) {
		m := &MockWhatsAppClient{}
		pc := whatsapp.PollCreate{Name: "lunch?", Options: []string{"a", "b"}, SelectableCount: 1}
		_, err := m.SendPollCreate(ctx, chat, pc)
		require.NoError(t, err)
		require.NotNil(t, m.LastSendPollCreate)
		require.Equal(t, "lunch?", m.LastSendPollCreate.Name)
	})

	t.Run("SendPollVote captures target + vote", func(t *testing.T) {
		m := &MockWhatsAppClient{}
		v := whatsapp.PollVote{OptionIndices: []int{0, 1}}
		_, err := m.SendPollVote(ctx, target, v)
		require.NoError(t, err)
		require.NotNil(t, m.LastPollVoteTarget)
		require.Equal(t, target, *m.LastPollVoteTarget)
		require.NotNil(t, m.LastSendPollVote)
		require.Equal(t, []int{0, 1}, m.LastSendPollVote.OptionIndices)
	})

	t.Run("SendContact captures ContactSend", func(t *testing.T) {
		m := &MockWhatsAppClient{}
		c := whatsapp.ContactSend{DisplayName: "Alice", Vcard: "BEGIN:VCARD"}
		_, err := m.SendContact(ctx, chat, c)
		require.NoError(t, err)
		require.NotNil(t, m.LastSendContact)
		require.Equal(t, "Alice", m.LastSendContact.DisplayName)
	})

	t.Run("SendLocation captures LocationSend", func(t *testing.T) {
		m := &MockWhatsAppClient{}
		l := whatsapp.LocationSend{Latitude: 1.5, Longitude: 2.5, Name: "HQ"}
		_, err := m.SendLocation(ctx, chat, l)
		require.NoError(t, err)
		require.NotNil(t, m.LastSendLocation)
		require.Equal(t, "HQ", m.LastSendLocation.Name)
	})
}
