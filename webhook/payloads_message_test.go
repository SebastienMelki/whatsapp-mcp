package webhook

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWebhookPayload_JSONTagsStable populates every field with a sentinel
// value, marshals the struct, and asserts each expected JSON tag appears in
// the output. This locks the wire contract (additive-only) for all downstream
// consumers.
func TestWebhookPayload_JSONTagsStable(t *testing.T) {
	wp := WebhookPayload{
		ID:        "id-sentinel",
		EventType: "message.received",
		Timestamp: time.Unix(1700000000, 0).UTC(),
		Data: MessageEventData{
			MessageID: "msg-sentinel",
		},
	}

	b, err := json.Marshal(wp)
	require.NoError(t, err)
	s := string(b)

	for _, tag := range []string{"id", "event_type", "timestamp", "data"} {
		assert.True(t, strings.Contains(s, `"`+tag+`"`),
			"expected JSON tag %q in output: %s", tag, s)
	}
}

// TestMessageEventData_JSONTagsStable covers every field of MessageEventData.
// Adding fields is safe; renaming or removing any tag asserted here is a
// breaking wire-contract change and MUST bump the EventType (e.g. .v2).
func TestMessageEventData_JSONTagsStable(t *testing.T) {
	m := MessageEventData{
		MessageID:         "id-sentinel",
		ChatJID:           "jid-sentinel",
		SenderJID:         "sender-sentinel",
		Text:              "text-sentinel",
		Timestamp:         time.Unix(1700000000, 0).UTC(),
		IsFromMe:          true,
		MessageType:       "type-sentinel",
		ChatName:          "chat-sentinel",
		SenderPushName:    "push-sentinel",
		SenderContactName: "contact-sentinel",
		IsGroup:           true,
		MediaMetadata: &MediaReference{
			MessageID: "media-id-sentinel",
			FileName:  "file-sentinel",
			FileSize:  123,
			MimeType:  "mime-sentinel",
			HasMedia:  true,
		},
	}

	b, err := json.Marshal(m)
	require.NoError(t, err)
	s := string(b)

	expected := []string{
		"message_id",
		"chat_jid",
		"sender_jid",
		"text",
		"timestamp",
		"is_from_me",
		"message_type",
		"chat_name",
		"sender_push_name",
		"sender_contact_name",
		"is_group",
		"media_metadata",
	}
	for _, tag := range expected {
		assert.True(t, strings.Contains(s, `"`+tag+`"`),
			"expected JSON tag %q in output: %s", tag, s)
	}
}

// TestMediaReference_JSONTagsStable pins the MediaReference wire contract.
func TestMediaReference_JSONTagsStable(t *testing.T) {
	mr := MediaReference{
		MessageID: "id-sentinel",
		FileName:  "file-sentinel",
		FileSize:  42,
		MimeType:  "mime-sentinel",
		HasMedia:  true,
	}
	b, err := json.Marshal(mr)
	require.NoError(t, err)
	s := string(b)

	for _, tag := range []string{"message_id", "file_name", "file_size", "mime_type", "has_media"} {
		assert.True(t, strings.Contains(s, `"`+tag+`"`),
			"expected JSON tag %q in output: %s", tag, s)
	}
}

// TestMessagePayloadAliases_SameReflectType asserts MessageReceivedPayload
// and MessageSentPayload are true Go aliases to MessageEventData (not
// redefinitions), so callers can freely construct `MessageEventData{}` where
// the alias is expected and vice versa.
func TestMessagePayloadAliases_SameReflectType(t *testing.T) {
	assert.Equal(t,
		reflect.TypeOf(MessageEventData{}),
		reflect.TypeOf(MessageReceivedPayload{}),
		"MessageReceivedPayload must be an alias of MessageEventData")
	assert.Equal(t,
		reflect.TypeOf(MessageEventData{}),
		reflect.TypeOf(MessageSentPayload{}),
		"MessageSentPayload must be an alias of MessageEventData")
}
