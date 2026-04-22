package whatsmeowadapter

import (
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"

	"github.com/stretchr/testify/require"
)

// TestGetTypeFromMessage_InteractiveProtoTypes asserts that the adapter
// recognises each MSG-10 proto variant and returns the canonical
// message_type label (not the generic "media" bucket). Logger arg is nil so
// the "unknown message type" warn path never fires.
func TestGetTypeFromMessage_InteractiveProtoTypes(t *testing.T) {
	cases := []struct {
		name string
		msg  *waE2E.Message
		want string
	}{
		{
			name: "buttons",
			msg:  &waE2E.Message{ButtonsMessage: &waE2E.ButtonsMessage{}},
			want: "buttons",
		},
		{
			name: "buttons_response",
			msg:  &waE2E.Message{ButtonsResponseMessage: &waE2E.ButtonsResponseMessage{}},
			want: "buttons_response",
		},
		{
			name: "list",
			msg:  &waE2E.Message{ListMessage: &waE2E.ListMessage{}},
			want: "list",
		},
		{
			name: "list_response",
			msg:  &waE2E.Message{ListResponseMessage: &waE2E.ListResponseMessage{}},
			want: "list_response",
		},
		{
			name: "template",
			msg:  &waE2E.Message{TemplateMessage: &waE2E.TemplateMessage{}},
			want: "template",
		},
		{
			name: "template_reply",
			msg:  &waE2E.Message{TemplateButtonReplyMessage: &waE2E.TemplateButtonReplyMessage{}},
			want: "template_reply",
		},
		{
			name: "interactive",
			msg:  &waE2E.Message{InteractiveMessage: &waE2E.InteractiveMessage{}},
			want: "interactive",
		},
		{
			name: "interactive_response",
			msg:  &waE2E.Message{InteractiveResponseMessage: &waE2E.InteractiveResponseMessage{}},
			want: "interactive_response",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, getTypeFromMessage(tc.msg, nil))
			require.Equal(t, tc.want, getMessageType(tc.msg, nil))
		})
	}
}

// TestExtractText_ResponseTypes pins the selected-title extraction for the
// MSG-10 response variants, plus prompt-body extraction for the outbound
// button/list forms. Missing fields fall back to "".
func TestExtractText_ResponseTypes(t *testing.T) {
	cases := []struct {
		name string
		msg  *waE2E.Message
		want string
	}{
		{
			name: "buttons_response_selected_display_text",
			msg: &waE2E.Message{ButtonsResponseMessage: &waE2E.ButtonsResponseMessage{
				Response: &waE2E.ButtonsResponseMessage_SelectedDisplayText{
					SelectedDisplayText: "Yes",
				},
			}},
			want: "Yes",
		},
		{
			name: "list_response_title",
			msg: &waE2E.Message{ListResponseMessage: &waE2E.ListResponseMessage{
				Title: strPtr("Option A"),
			}},
			want: "Option A",
		},
		{
			name: "interactive_response_body_text",
			msg: &waE2E.Message{InteractiveResponseMessage: &waE2E.InteractiveResponseMessage{
				Body: &waE2E.InteractiveResponseMessage_Body{
					Text: strPtr("Body content"),
				},
			}},
			want: "Body content",
		},
		{
			name: "template_button_reply_selected_display_text",
			msg: &waE2E.Message{TemplateButtonReplyMessage: &waE2E.TemplateButtonReplyMessage{
				SelectedDisplayText: strPtr("Pick me"),
			}},
			want: "Pick me",
		},
		{
			name: "buttons_content_text",
			msg: &waE2E.Message{ButtonsMessage: &waE2E.ButtonsMessage{
				ContentText: strPtr("Are you sure?"),
			}},
			want: "Are you sure?",
		},
		{
			name: "list_description",
			msg: &waE2E.Message{ListMessage: &waE2E.ListMessage{
				Description: strPtr("Choose one"),
			}},
			want: "Choose one",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, extractText(tc.msg))
		})
	}
}

// strPtr returns a pointer to s — needed because the generated protobuf
// setters in this module use pointer-to-string fields.
func strPtr(s string) *string { return &s }
