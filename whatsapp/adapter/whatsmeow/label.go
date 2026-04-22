package whatsmeowadapter

import "go.mau.fi/whatsmeow/proto/waE2E"

// messageLabel returns a short bracket-label ("[Image]", "[Video]", …) for
// media / reaction / contact / location / protocol messages. It returns ""
// when msg doesn't match any labeled type.
//
// Introduced in Plan 03 (D-14). In this plan it has exactly one call site —
// translateMessage in translate.go. Plan 06 (D-13, distinct commit) replaces
// the inline media-label ladder in parseHistoryMessage / the domain copy in
// whatsapp/handlers_*.go with calls to this helper.
func messageLabel(msg *waE2E.Message) string {
	if msg == nil {
		return ""
	}
	switch {
	case msg.GetImageMessage() != nil:
		return "[Image]"
	case msg.GetVideoMessage() != nil:
		return "[Video]"
	case msg.GetAudioMessage() != nil:
		return "[Audio]"
	case msg.GetDocumentMessage() != nil:
		return "[Document]"
	case msg.GetStickerMessage() != nil:
		return "[Sticker]"
	case msg.GetContactMessage() != nil, msg.GetContactsArrayMessage() != nil:
		return "[Contact]"
	case msg.GetLocationMessage() != nil, msg.GetLiveLocationMessage() != nil:
		return "[Location]"
	case msg.GetReactionMessage() != nil, msg.GetEncReactionMessage() != nil:
		return "[Reaction]"
	case msg.GetProtocolMessage() != nil:
		return "[Protocol]"
	}
	return ""
}
