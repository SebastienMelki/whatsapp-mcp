package whatsmeowadapter

import (
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"

	"whatsapp-mcp/whatsapp"
)

// The helpers in this file are COPIES of logic still present in whatsapp/handlers_*.go
// and whatsapp/media.go. Plan 04 rewires the domain side to consume this adapter and
// then deletes the whatsapp/ copies. Keeping duplicates here is deliberate — it lets
// Plan 03 land without breaking existing call sites.

// extractQuotedContext returns the *waE2E.ContextInfo for a message that
// carries one (MSG-05). Quoted/reply metadata can hang off any of several
// message subtypes; return the first non-nil one. Nil when the message has
// no reply context.
func extractQuotedContext(msg *waE2E.Message) *waE2E.ContextInfo {
	if msg == nil {
		return nil
	}
	if et := msg.GetExtendedTextMessage(); et != nil {
		if ctx := et.GetContextInfo(); ctx != nil {
			return ctx
		}
	}
	if im := msg.GetImageMessage(); im != nil {
		if ctx := im.GetContextInfo(); ctx != nil {
			return ctx
		}
	}
	if vm := msg.GetVideoMessage(); vm != nil {
		if ctx := vm.GetContextInfo(); ctx != nil {
			return ctx
		}
	}
	if am := msg.GetAudioMessage(); am != nil {
		if ctx := am.GetContextInfo(); ctx != nil {
			return ctx
		}
	}
	if dm := msg.GetDocumentMessage(); dm != nil {
		if ctx := dm.GetContextInfo(); ctx != nil {
			return ctx
		}
	}
	if sm := msg.GetStickerMessage(); sm != nil {
		if ctx := sm.GetContextInfo(); ctx != nil {
			return ctx
		}
	}
	return nil
}

// extractText extracts text content from a WhatsApp message.
// It checks extended text first, then plain text, then media captions.
func extractText(msg *waE2E.Message) string {
	if msg == nil {
		return ""
	}
	if extended := msg.GetExtendedTextMessage(); extended != nil {
		return extended.GetText()
	}
	if text := msg.GetConversation(); text != "" {
		return text
	}
	if img := msg.GetImageMessage(); img != nil {
		return img.GetCaption()
	}
	if vid := msg.GetVideoMessage(); vid != nil {
		return vid.GetCaption()
	}
	if doc := msg.GetDocumentMessage(); doc != nil {
		return doc.GetCaption()
	}
	// MSG-10: response / prompt text for button/list/template/interactive
	// messages. Ordered most-specific-first so response bodies (which carry
	// the user's selected option title) win over prompt bodies when both are
	// present on the same message.
	if br := msg.GetButtonsResponseMessage(); br != nil {
		return br.GetSelectedDisplayText()
	}
	if lr := msg.GetListResponseMessage(); lr != nil {
		return lr.GetTitle()
	}
	if ir := msg.GetInteractiveResponseMessage(); ir != nil {
		return ir.GetBody().GetText()
	}
	if tr := msg.GetTemplateButtonReplyMessage(); tr != nil {
		return tr.GetSelectedDisplayText()
	}
	if b := msg.GetButtonsMessage(); b != nil {
		return b.GetContentText()
	}
	if l := msg.GetListMessage(); l != nil {
		return l.GetDescription()
	}
	return ""
}

// getTypeFromMessage returns the high-level message type.
// Possible values are text, media, reaction, poll, or unknown.
// D-15: preserves the Warn-on-unknown-type log via the injected logger.
func getTypeFromMessage(msg *waE2E.Message, log waLog.Logger) string {
	if msg == nil {
		return "unknown"
	}
	switch {
	case msg.ViewOnceMessage != nil:
		return getTypeFromMessage(msg.ViewOnceMessage.Message, log)
	case msg.ViewOnceMessageV2 != nil:
		return getTypeFromMessage(msg.ViewOnceMessageV2.Message, log)
	case msg.ViewOnceMessageV2Extension != nil:
		return getTypeFromMessage(msg.ViewOnceMessageV2Extension.Message, log)
	case msg.EphemeralMessage != nil:
		return getTypeFromMessage(msg.EphemeralMessage.Message, log)
	case msg.DocumentWithCaptionMessage != nil:
		return getTypeFromMessage(msg.DocumentWithCaptionMessage.Message, log)
	case msg.ReactionMessage != nil, msg.EncReactionMessage != nil:
		return "reaction"
	case msg.PollCreationMessage != nil, msg.PollCreationMessageV3 != nil, msg.PollUpdateMessage != nil:
		return "poll"
	// MSG-10: interactive message types. Checked before the generic media
	// fallback so getMediaTypeFromMessage can dispatch the correct label.
	case msg.GetButtonsMessage() != nil,
		msg.GetButtonsResponseMessage() != nil,
		msg.GetListMessage() != nil,
		msg.GetListResponseMessage() != nil,
		msg.GetTemplateMessage() != nil,
		msg.GetTemplateButtonReplyMessage() != nil,
		msg.GetInteractiveMessage() != nil,
		msg.GetInteractiveResponseMessage() != nil:
		return getMediaTypeFromMessage(msg)
	case getMediaTypeFromMessage(msg) != "":
		return "media"
	case msg.Conversation != nil, msg.ExtendedTextMessage != nil, msg.ProtocolMessage != nil:
		return "text"
	default:
		if log != nil {
			log.Warnf("unknown message type: %v", msg)
		}
		return "unknown"
	}
}

// getMessageType returns a user-friendly message type string. For media messages,
// it returns the specific media type instead of the generic "media".
func getMessageType(msg *waE2E.Message, log waLog.Logger) string {
	msgType := getTypeFromMessage(msg, log)
	if msgType == "media" {
		if mt := getMediaTypeFromMessage(msg); mt != "" {
			return mt
		}
	}
	return msgType
}

// getMediaTypeFromMessage returns the specific media type from a message.
// It returns the empty string if the message is not media.
func getMediaTypeFromMessage(msg *waE2E.Message) string {
	if msg == nil {
		return ""
	}
	switch {
	case msg.ViewOnceMessage != nil:
		return getMediaTypeFromMessage(msg.ViewOnceMessage.Message)
	case msg.ViewOnceMessageV2 != nil:
		return getMediaTypeFromMessage(msg.ViewOnceMessageV2.Message)
	case msg.ViewOnceMessageV2Extension != nil:
		return getMediaTypeFromMessage(msg.ViewOnceMessageV2Extension.Message)
	case msg.EphemeralMessage != nil:
		return getMediaTypeFromMessage(msg.EphemeralMessage.Message)
	case msg.DocumentWithCaptionMessage != nil:
		return getMediaTypeFromMessage(msg.DocumentWithCaptionMessage.Message)
	case msg.ExtendedTextMessage != nil && msg.ExtendedTextMessage.Title != nil:
		return "url"
	case msg.StickerMessage != nil:
		return "sticker"
	case msg.ImageMessage != nil:
		return "image"
	case msg.DocumentMessage != nil:
		return "document"
	case msg.AudioMessage != nil:
		if msg.AudioMessage.GetPTT() {
			return "ptt"
		}
		return "audio"
	case msg.VideoMessage != nil:
		if msg.VideoMessage.GetGifPlayback() {
			return "gif"
		}
		return "video"
	case msg.ContactMessage != nil:
		return "vcard"
	case msg.ContactsArrayMessage != nil:
		return "contact_array"
	case msg.ButtonsMessage != nil:
		return "buttons"
	case msg.ButtonsResponseMessage != nil:
		return "buttons_response"
	case msg.ListMessage != nil:
		return "list"
	case msg.ListResponseMessage != nil:
		return "list_response"
	case msg.TemplateMessage != nil:
		return "template"
	case msg.TemplateButtonReplyMessage != nil:
		return "template_reply"
	case msg.InteractiveMessage != nil:
		return "interactive"
	case msg.InteractiveResponseMessage != nil:
		return "interactive_response"
	case msg.OrderMessage != nil:
		return "order"
	case msg.ProductMessage != nil:
		return "product"
	default:
		return ""
	}
}

// extractMediaRef returns a domain-shaped MediaRef for the media-bearing portion of
// msg, or nil if msg has no downloadable media. Returned refs carry the whatsmeow-
// independent decryption fields needed by Adapter.Download (MediaKey, DirectPath,
// FileSHA256, FileEncSHA256, MimeType, FileLength) plus the parent MessageID.
func extractMediaRef(msg *waE2E.Message, messageID string) *whatsapp.MediaRef {
	if msg == nil {
		return nil
	}
	switch {
	case msg.GetImageMessage() != nil:
		m := msg.GetImageMessage()
		return &whatsapp.MediaRef{
			MessageID:     messageID,
			MediaType:     whatsapp.MediaImage,
			MediaKey:      m.GetMediaKey(),
			DirectPath:    m.GetDirectPath(),
			FileSHA256:    m.GetFileSHA256(),
			FileEncSHA256: m.GetFileEncSHA256(),
			MimeType:      m.GetMimetype(),
			FileLength:    int64(m.GetFileLength()),
		}
	case msg.GetVideoMessage() != nil:
		m := msg.GetVideoMessage()
		return &whatsapp.MediaRef{
			MessageID:     messageID,
			MediaType:     whatsapp.MediaVideo,
			MediaKey:      m.GetMediaKey(),
			DirectPath:    m.GetDirectPath(),
			FileSHA256:    m.GetFileSHA256(),
			FileEncSHA256: m.GetFileEncSHA256(),
			MimeType:      m.GetMimetype(),
			FileLength:    int64(m.GetFileLength()),
		}
	case msg.GetAudioMessage() != nil:
		m := msg.GetAudioMessage()
		return &whatsapp.MediaRef{
			MessageID:     messageID,
			MediaType:     whatsapp.MediaAudio,
			MediaKey:      m.GetMediaKey(),
			DirectPath:    m.GetDirectPath(),
			FileSHA256:    m.GetFileSHA256(),
			FileEncSHA256: m.GetFileEncSHA256(),
			MimeType:      m.GetMimetype(),
			FileLength:    int64(m.GetFileLength()),
		}
	case msg.GetDocumentMessage() != nil:
		m := msg.GetDocumentMessage()
		return &whatsapp.MediaRef{
			MessageID:     messageID,
			MediaType:     whatsapp.MediaDocument,
			MediaKey:      m.GetMediaKey(),
			DirectPath:    m.GetDirectPath(),
			FileSHA256:    m.GetFileSHA256(),
			FileEncSHA256: m.GetFileEncSHA256(),
			MimeType:      m.GetMimetype(),
			FileLength:    int64(m.GetFileLength()),
		}
	case msg.GetStickerMessage() != nil:
		m := msg.GetStickerMessage()
		return &whatsapp.MediaRef{
			MessageID:     messageID,
			MediaType:     whatsapp.MediaSticker,
			MediaKey:      m.GetMediaKey(),
			DirectPath:    m.GetDirectPath(),
			FileSHA256:    m.GetFileSHA256(),
			FileEncSHA256: m.GetFileEncSHA256(),
			MimeType:      m.GetMimetype(),
			FileLength:    int64(m.GetFileLength()),
		}
	}
	return nil
}

// parseHistoryMessage parses a WebMessageInfo from a history sync into a domain
// whatsapp.IncomingMessage. Returns nil if the message cannot be parsed.
//
// Method on *Adapter so it has access to a.wa.ParseWebMessage, a.wa.Store, and
// a.log. The inline media-label ladder is preserved verbatim from the domain
// copy in whatsapp/handlers_history.go — Plan 06 (D-13) collapses both copies
// into calls to messageLabel as a distinct reviewable commit.
func (a *Adapter) parseHistoryMessage(
	ownJID types.JID,
	chatJID types.JID,
	msg *waWeb.WebMessageInfo,
	pushNameMap map[string]string,
) *whatsapp.IncomingMessage {
	// try ParseWebMessage first
	parsedMsg, parseErr := a.wa.ParseWebMessage(chatJID, msg)
	if parseErr == nil {
		info := parsedMsg.Info

		pushName := info.PushName
		if pushName == "" {
			pushName = pushNameMap[info.Sender.String()]
		}

		msg := msg.GetMessage()
		if msg == nil {
			a.log.Debugf("Skipping nil message in history")
			return nil
		}
		text := extractText(msg)
		if text == "" {
			if label := messageLabel(msg); label != "" {
				text = label
			} else {
				a.log.Warnf("unknown message type: %v", msg)
				text = "[Unknown message type]"
			}
		}

		return &whatsapp.IncomingMessage{
			ID:          info.ID,
			Text:        text,
			MessageType: getMessageType(msg, a.log),
			PushName:    pushName,
			ChatJID:     wrapJID(chatJID),
			SenderJID:   wrapJID(info.Sender),
			Timestamp:   info.Timestamp,
			IsFromMe:    info.IsFromMe,
			IsGroup:     chatJID.Server == types.GroupServer,
			Media:       extractMediaRef(msg, info.ID),
		}
	}

	// fallback to manual parsing
	key := msg.GetKey()
	if key == nil {
		return nil
	}
	messageID := key.GetID()
	fromMe := key.GetFromMe()
	timestamp := time.Unix(int64(msg.GetMessageTimestamp()), 0)

	var senderJID types.JID
	switch {
	case fromMe:
		senderJID = ownJID
	case key.GetParticipant() != "":
		j, err := types.ParseJID(key.GetParticipant())
		if err != nil {
			a.log.Debugf("Failed to parse participant JID: %v", err)
			return nil
		}
		senderJID = j
	default:
		j, err := types.ParseJID(key.GetRemoteJID())
		if err != nil {
			a.log.Debugf("Failed to parse remote JID: %v", err)
			return nil
		}
		senderJID = j
	}

	pushName := msg.GetPushName()
	if pushName == "" {
		pushName = pushNameMap[senderJID.String()]
	}

	text := extractText(msg.GetMessage())
	if text == "" {
		text = "[Media or unknown]"
	}

	return &whatsapp.IncomingMessage{
		ID:          messageID,
		Text:        text,
		MessageType: getMessageType(msg.GetMessage(), a.log),
		PushName:    pushName,
		ChatJID:     wrapJID(chatJID),
		SenderJID:   wrapJID(senderJID),
		Timestamp:   timestamp,
		IsFromMe:    fromMe,
		IsGroup:     chatJID.Server == types.GroupServer,
		Media:       extractMediaRef(msg.GetMessage(), messageID),
	}
}
