package whatsmeowadapter

import (
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"whatsapp-mcp/whatsapp"
)

// mustJID parses j or fails the test (fixture-helper to keep tests readable).
func mustJID(t *testing.T, s string) whatsapp.JID {
	t.Helper()
	jid, err := whatsapp.ParseJID(s)
	require.NoError(t, err)
	return jid
}

func TestMakeContextInfo(t *testing.T) {
	chat := mustJID(t, "1234567890@s.whatsapp.net")

	t.Run("nil_when_both_zero", func(t *testing.T) {
		assert.Nil(t, makeContextInfo(nil, 0))
	})

	t.Run("reply_only", func(t *testing.T) {
		ref := &whatsapp.MessageRef{Chat: chat, ID: "MSG123", FromMe: false}
		ci := makeContextInfo(ref, 0)
		require.NotNil(t, ci)
		assert.Equal(t, "MSG123", ci.GetStanzaID())
		assert.Equal(t, chat.String(), ci.GetParticipant())
		require.NotNil(t, ci.QuotedMessage, "T-06.1-06: QuotedMessage must be non-nil")
		assert.Equal(t, "", ci.QuotedMessage.GetConversation())
		assert.Nil(t, ci.Expiration)
	})

	t.Run("ephemeral_only", func(t *testing.T) {
		ci := makeContextInfo(nil, 30*time.Second)
		require.NotNil(t, ci)
		assert.Equal(t, uint32(30), ci.GetExpiration())
		assert.Nil(t, ci.StanzaID)
		assert.Nil(t, ci.QuotedMessage)
	})

	t.Run("both_set", func(t *testing.T) {
		ref := &whatsapp.MessageRef{Chat: chat, ID: "MSG456", FromMe: true}
		ci := makeContextInfo(ref, 60*time.Second)
		require.NotNil(t, ci)
		assert.Equal(t, "MSG456", ci.GetStanzaID())
		assert.Equal(t, uint32(60), ci.GetExpiration())
		require.NotNil(t, ci.QuotedMessage)
	})
}

func TestWrapViewOnce(t *testing.T) {
	inner := &waE2E.Message{Conversation: stringPtr("hi")}
	out := wrapViewOnce(inner)
	require.NotNil(t, out.ViewOnceMessage)
	assert.Equal(t, inner, out.ViewOnceMessage.GetMessage())
}

func TestBuildTextMessage(t *testing.T) {
	chat := mustJID(t, "1234567890@s.whatsapp.net")

	t.Run("plain_body_uses_conversation", func(t *testing.T) {
		out := buildTextMessage(whatsapp.TextSend{Body: "hello"})
		assert.Equal(t, "hello", out.GetConversation())
		assert.Nil(t, out.ExtendedTextMessage)
	})

	t.Run("with_replyto_uses_extended_text", func(t *testing.T) {
		ref := &whatsapp.MessageRef{Chat: chat, ID: "ABC", FromMe: false}
		out := buildTextMessage(whatsapp.TextSend{Body: "reply", ReplyTo: ref})
		require.NotNil(t, out.ExtendedTextMessage)
		assert.Equal(t, "reply", out.ExtendedTextMessage.GetText())
		ci := out.ExtendedTextMessage.GetContextInfo()
		require.NotNil(t, ci)
		assert.Equal(t, "ABC", ci.GetStanzaID())
		require.NotNil(t, ci.QuotedMessage)
	})

	t.Run("with_ephemeral_30s", func(t *testing.T) {
		out := buildTextMessage(whatsapp.TextSend{Body: "x", Ephemeral: 30 * time.Second})
		require.NotNil(t, out.ExtendedTextMessage)
		assert.Equal(t, uint32(30), out.ExtendedTextMessage.GetContextInfo().GetExpiration())
	})
}

func TestBuildMediaMessage(t *testing.T) {
	uploaded := whatsmeow.UploadResponse{
		URL:           "https://example.test/u",
		DirectPath:    "/v/t62/x",
		MediaKey:      []byte("mediakey"),
		FileEncSHA256: []byte("encsha"),
		FileSHA256:    []byte("sha"),
		FileLength:    1024,
	}
	chat := mustJID(t, "1234567890@s.whatsapp.net")
	ref := &whatsapp.MessageRef{Chat: chat, ID: "Q1"}

	cases := []struct {
		name      string
		typ       whatsapp.MediaType
		mime      string
		caption   string
		fileName  string
		assertMsg func(t *testing.T, m *waE2E.Message)
	}{
		{
			name: "MediaImage", typ: whatsapp.MediaImage, mime: "image/jpeg", caption: "cap",
			assertMsg: func(t *testing.T, m *waE2E.Message) {
				require.NotNil(t, m.ImageMessage)
				assert.Equal(t, "https://example.test/u", m.ImageMessage.GetURL())
				assert.Equal(t, "image/jpeg", m.ImageMessage.GetMimetype())
				assert.Equal(t, "cap", m.ImageMessage.GetCaption())
				assert.Equal(t, []byte("mediakey"), m.ImageMessage.GetMediaKey())
				assert.Equal(t, uint64(1024), m.ImageMessage.GetFileLength())
				require.NotNil(t, m.ImageMessage.GetContextInfo())
				assert.Equal(t, "Q1", m.ImageMessage.GetContextInfo().GetStanzaID())
			},
		},
		{
			name: "MediaVideo", typ: whatsapp.MediaVideo, mime: "video/mp4", caption: "vid",
			assertMsg: func(t *testing.T, m *waE2E.Message) {
				require.NotNil(t, m.VideoMessage)
				assert.Equal(t, "video/mp4", m.VideoMessage.GetMimetype())
				assert.Equal(t, "vid", m.VideoMessage.GetCaption())
			},
		},
		{
			name: "MediaAudio", typ: whatsapp.MediaAudio, mime: "audio/ogg; codecs=opus",
			assertMsg: func(t *testing.T, m *waE2E.Message) {
				require.NotNil(t, m.AudioMessage)
				assert.Equal(t, "audio/ogg; codecs=opus", m.AudioMessage.GetMimetype())
			},
		},
		{
			name: "MediaDocument", typ: whatsapp.MediaDocument, mime: "application/pdf", fileName: "f.pdf", caption: "doc",
			assertMsg: func(t *testing.T, m *waE2E.Message) {
				require.NotNil(t, m.DocumentMessage)
				assert.Equal(t, "f.pdf", m.DocumentMessage.GetFileName())
				assert.Equal(t, "application/pdf", m.DocumentMessage.GetMimetype())
				assert.Equal(t, "doc", m.DocumentMessage.GetCaption())
			},
		},
		{
			name: "MediaSticker", typ: whatsapp.MediaSticker, mime: "image/webp",
			assertMsg: func(t *testing.T, m *waE2E.Message) {
				require.NotNil(t, m.StickerMessage)
				assert.Equal(t, "image/webp", m.StickerMessage.GetMimetype())
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			upload := whatsapp.MediaUpload{
				Type:     tc.typ,
				MIME:     tc.mime,
				Caption:  tc.caption,
				FileName: tc.fileName,
				ReplyTo:  ref,
			}
			out, err := buildMediaMessage(upload, uploaded)
			require.NoError(t, err)
			require.NotNil(t, out)
			tc.assertMsg(t, out)
		})
	}

	t.Run("ViewOnce_image_via_wrapper", func(t *testing.T) {
		upload := whatsapp.MediaUpload{Type: whatsapp.MediaImage, MIME: "image/jpeg", ViewOnce: true}
		inner, err := buildMediaMessage(upload, uploaded)
		require.NoError(t, err)
		wrapped := wrapViewOnce(inner)
		require.NotNil(t, wrapped.ViewOnceMessage)
		require.NotNil(t, wrapped.ViewOnceMessage.GetMessage())
		require.NotNil(t, wrapped.ViewOnceMessage.GetMessage().ImageMessage,
			"ViewOnce envelope must carry the inner ImageMessage (D-09)")
	})

	t.Run("unknown_media_type_returns_error", func(t *testing.T) {
		_, err := buildMediaMessage(whatsapp.MediaUpload{Type: whatsapp.MediaUnknown}, uploaded)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unsupported media type")
	})
}

func TestBuildReaction(t *testing.T) {
	chat := mustJID(t, "1234567890@s.whatsapp.net")
	ref := whatsapp.MessageRef{Chat: chat, ID: "MSGID", FromMe: true}

	t.Run("emoji_set", func(t *testing.T) {
		out := buildReaction(ref, "👍")
		require.NotNil(t, out.ReactionMessage)
		assert.Equal(t, "👍", out.ReactionMessage.GetText())
		k := out.ReactionMessage.GetKey()
		require.NotNil(t, k)
		assert.Equal(t, chat.String(), k.GetRemoteJID())
		assert.Equal(t, "MSGID", k.GetID())
		assert.True(t, k.GetFromMe())
		assert.NotZero(t, out.ReactionMessage.GetSenderTimestampMS())
	})

	t.Run("empty_emoji_clears_with_explicit_empty_text", func(t *testing.T) {
		out := buildReaction(ref, "")
		require.NotNil(t, out.ReactionMessage)
		require.NotNil(t, out.ReactionMessage.Text, "D-02: Text must be non-nil empty string, not nil")
		assert.Equal(t, "", out.ReactionMessage.GetText())
	})
}

func TestBuildPollCreate(t *testing.T) {
	t.Run("basic_poll", func(t *testing.T) {
		out, err := buildPollCreate(whatsapp.PollCreate{
			Name:            "lunch?",
			Options:         []string{"yes", "no"},
			SelectableCount: 1,
		})
		require.NoError(t, err)
		require.NotNil(t, out.PollCreationMessage)
		assert.Equal(t, "lunch?", out.PollCreationMessage.GetName())
		require.Len(t, out.PollCreationMessage.GetOptions(), 2)
		assert.Equal(t, "yes", out.PollCreationMessage.GetOptions()[0].GetOptionName())
		assert.Equal(t, uint32(1), out.PollCreationMessage.GetSelectableOptionsCount())
		require.NotNil(t, out.MessageContextInfo)
		assert.Len(t, out.MessageContextInfo.MessageSecret, 32, "MessageSecret must be 32 random bytes")
	})

	t.Run("clamps_selectable_count_to_one", func(t *testing.T) {
		out, err := buildPollCreate(whatsapp.PollCreate{Name: "n", Options: []string{"a"}, SelectableCount: 0})
		require.NoError(t, err)
		assert.Equal(t, uint32(1), out.PollCreationMessage.GetSelectableOptionsCount(),
			"T-06.1-07: SelectableCount<1 must clamp to 1")
	})

	t.Run("empty_options_returns_error", func(t *testing.T) {
		_, err := buildPollCreate(whatsapp.PollCreate{Name: "n", Options: nil, SelectableCount: 1})
		require.Error(t, err)
	})

	t.Run("with_ephemeral_attaches_context_info", func(t *testing.T) {
		out, err := buildPollCreate(whatsapp.PollCreate{
			Name: "n", Options: []string{"x"}, SelectableCount: 1, Ephemeral: 45 * time.Second,
		})
		require.NoError(t, err)
		require.NotNil(t, out.PollCreationMessage.GetContextInfo())
		assert.Equal(t, uint32(45), out.PollCreationMessage.GetContextInfo().GetExpiration())
	})
}

func TestBuildContactMessage(t *testing.T) {
	chat := mustJID(t, "1234567890@s.whatsapp.net")
	ref := &whatsapp.MessageRef{Chat: chat, ID: "Q"}
	out := buildContactMessage(whatsapp.ContactSend{
		DisplayName: "Alice",
		Vcard:       "BEGIN:VCARD\nFN:Alice\nEND:VCARD",
		ReplyTo:     ref,
		Ephemeral:   30 * time.Second,
	})
	require.NotNil(t, out.ContactMessage)
	assert.Equal(t, "Alice", out.ContactMessage.GetDisplayName())
	assert.Contains(t, out.ContactMessage.GetVcard(), "FN:Alice")
	require.NotNil(t, out.ContactMessage.GetContextInfo())
	assert.Equal(t, "Q", out.ContactMessage.GetContextInfo().GetStanzaID())
	assert.Equal(t, uint32(30), out.ContactMessage.GetContextInfo().GetExpiration())
}

func TestBuildLocationMessage(t *testing.T) {
	out := buildLocationMessage(whatsapp.LocationSend{
		Latitude:  37.7749,
		Longitude: -122.4194,
		Name:      "SF",
		Address:   "California",
	})
	require.NotNil(t, out.LocationMessage)
	assert.InDelta(t, 37.7749, out.LocationMessage.GetDegreesLatitude(), 1e-6)
	assert.InDelta(t, -122.4194, out.LocationMessage.GetDegreesLongitude(), 1e-6)
	assert.Equal(t, "SF", out.LocationMessage.GetName())
	assert.Equal(t, "California", out.LocationMessage.GetAddress())
	assert.Nil(t, out.LocationMessage.GetContextInfo(), "no replyto/ephemeral → no ContextInfo")
}

func TestMediaTypeToWhatsmeow(t *testing.T) {
	cases := []struct {
		in   whatsapp.MediaType
		want whatsmeow.MediaType
		err  bool
	}{
		{whatsapp.MediaImage, whatsmeow.MediaImage, false},
		{whatsapp.MediaSticker, whatsmeow.MediaImage, false},
		{whatsapp.MediaVideo, whatsmeow.MediaVideo, false},
		{whatsapp.MediaAudio, whatsmeow.MediaAudio, false},
		{whatsapp.MediaDocument, whatsmeow.MediaDocument, false},
		{whatsapp.MediaUnknown, "", true},
	}
	for _, tc := range cases {
		got, err := mediaTypeToWhatsmeow(tc.in)
		if tc.err {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		assert.Equal(t, tc.want, got)
	}
}

// stringPtr is a tiny helper used only in the wrapViewOnce test.
func stringPtr(s string) *string { return &s }
