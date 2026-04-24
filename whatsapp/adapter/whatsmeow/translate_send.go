package whatsmeowadapter

import (
	"crypto/rand"
	"fmt"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"whatsapp-mcp/whatsapp"
)

// This file contains pure DTO → waE2E protobuf translators used by the
// outbound sender methods on *Adapter. They take only domain types (and, for
// media, the result of a prior whatsmeow.Client.Upload) so they can be
// covered by unit tests without instantiating a *whatsmeow.Client (D-13).

// makeContextInfo builds a *waE2E.ContextInfo carrying ReplyTo (D-07) and/or
// Ephemeral (D-10). Returns nil when both are zero so the adapter does not
// attach an empty ContextInfo to outbound messages.
//
// Per T-06.1-06: when ReplyTo is non-nil, QuotedMessage is populated with a
// non-nil *waE2E.Message{Conversation: proto.String("")} placeholder because
// whatsmeow expects QuotedMessage to be a non-nil pointer when the reply
// fields are set.
func makeContextInfo(replyTo *whatsapp.MessageRef, ephemeral time.Duration) *waE2E.ContextInfo {
	if replyTo == nil && ephemeral == 0 {
		return nil
	}
	ci := &waE2E.ContextInfo{}
	if replyTo != nil {
		ci.StanzaID = proto.String(replyTo.ID)
		ci.Participant = proto.String(replyTo.Chat.String())
		ci.QuotedMessage = &waE2E.Message{Conversation: proto.String("")}
	}
	if ephemeral > 0 {
		// WhatsApp's supported ephemeral durations (24h, 7d, 90d) are all
		// well under math.MaxUint32 seconds (~136 years), so the float64 ->
		// uint32 conversion of ephemeral.Seconds() does not overflow in
		// practice. If a future WhatsApp change introduces longer ephemeral
		// windows this truncation would silently wrap — callers construct
		// Ephemeral from the documented set, so no explicit guard is added
		// here for 06.1.
		ci.Expiration = proto.Uint32(uint32(ephemeral.Seconds()))
	}
	return ci
}

// wrapViewOnce wraps inner in a ViewOnceMessage envelope (D-09).
func wrapViewOnce(inner *waE2E.Message) *waE2E.Message {
	return &waE2E.Message{
		ViewOnceMessage: &waE2E.FutureProofMessage{Message: inner},
	}
}

// buildTextMessage builds a text-bearing *waE2E.Message. Plain bodies with no
// ReplyTo/Ephemeral use the compact Conversation form; anything richer uses
// ExtendedTextMessage so ContextInfo can be attached.
func buildTextMessage(msg whatsapp.TextSend) *waE2E.Message {
	ctxInfo := makeContextInfo(msg.ReplyTo, msg.Ephemeral)
	if ctxInfo == nil {
		return &waE2E.Message{Conversation: proto.String(msg.Body)}
	}
	return &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text:        proto.String(msg.Body),
			ContextInfo: ctxInfo,
		},
	}
}

// buildMediaMessage builds a media-bearing *waE2E.Message from a domain
// MediaUpload + the result of a prior whatsmeow Upload call. ViewOnce
// wrapping is the caller's responsibility (Adapter.SendMedia applies
// wrapViewOnce after this returns).
func buildMediaMessage(upload whatsapp.MediaUpload, uploaded whatsmeow.UploadResponse) (*waE2E.Message, error) {
	ctxInfo := makeContextInfo(upload.ReplyTo, upload.Ephemeral)
	fileLen := proto.Uint64(uploaded.FileLength)

	switch upload.Type {
	case whatsapp.MediaImage:
		return &waE2E.Message{
			ImageMessage: &waE2E.ImageMessage{
				URL:           proto.String(uploaded.URL),
				DirectPath:    proto.String(uploaded.DirectPath),
				MediaKey:      uploaded.MediaKey,
				FileEncSHA256: uploaded.FileEncSHA256,
				FileSHA256:    uploaded.FileSHA256,
				FileLength:    fileLen,
				Mimetype:      proto.String(upload.MIME),
				Caption:       proto.String(upload.Caption),
				ContextInfo:   ctxInfo,
			},
		}, nil
	case whatsapp.MediaVideo:
		return &waE2E.Message{
			VideoMessage: &waE2E.VideoMessage{
				URL:           proto.String(uploaded.URL),
				DirectPath:    proto.String(uploaded.DirectPath),
				MediaKey:      uploaded.MediaKey,
				FileEncSHA256: uploaded.FileEncSHA256,
				FileSHA256:    uploaded.FileSHA256,
				FileLength:    fileLen,
				Mimetype:      proto.String(upload.MIME),
				Caption:       proto.String(upload.Caption),
				ContextInfo:   ctxInfo,
			},
		}, nil
	case whatsapp.MediaAudio:
		return &waE2E.Message{
			AudioMessage: &waE2E.AudioMessage{
				URL:           proto.String(uploaded.URL),
				DirectPath:    proto.String(uploaded.DirectPath),
				MediaKey:      uploaded.MediaKey,
				FileEncSHA256: uploaded.FileEncSHA256,
				FileSHA256:    uploaded.FileSHA256,
				FileLength:    fileLen,
				Mimetype:      proto.String(upload.MIME),
				ContextInfo:   ctxInfo,
			},
		}, nil
	case whatsapp.MediaDocument:
		return &waE2E.Message{
			DocumentMessage: &waE2E.DocumentMessage{
				URL:           proto.String(uploaded.URL),
				DirectPath:    proto.String(uploaded.DirectPath),
				MediaKey:      uploaded.MediaKey,
				FileEncSHA256: uploaded.FileEncSHA256,
				FileSHA256:    uploaded.FileSHA256,
				FileLength:    fileLen,
				Mimetype:      proto.String(upload.MIME),
				FileName:      proto.String(upload.FileName),
				Caption:       proto.String(upload.Caption),
				ContextInfo:   ctxInfo,
			},
		}, nil
	case whatsapp.MediaSticker:
		return &waE2E.Message{
			StickerMessage: &waE2E.StickerMessage{
				URL:           proto.String(uploaded.URL),
				DirectPath:    proto.String(uploaded.DirectPath),
				MediaKey:      uploaded.MediaKey,
				FileEncSHA256: uploaded.FileEncSHA256,
				FileSHA256:    uploaded.FileSHA256,
				FileLength:    fileLen,
				Mimetype:      proto.String(upload.MIME),
				ContextInfo:   ctxInfo,
			},
		}, nil
	default:
		return nil, fmt.Errorf("buildMediaMessage: unsupported media type %q", upload.Type.String())
	}
}

// buildReaction builds a *waE2E.Message{ReactionMessage}. Empty emoji clears
// the reaction (D-02): Text is set to proto.String("") rather than nil so the
// receiver can tell "clear" from "absent".
func buildReaction(target whatsapp.MessageRef, emoji string) *waE2E.Message {
	return &waE2E.Message{
		ReactionMessage: &waE2E.ReactionMessage{
			Key: &waCommon.MessageKey{
				RemoteJID: proto.String(target.Chat.String()),
				FromMe:    proto.Bool(target.FromMe),
				ID:        proto.String(target.ID),
			},
			Text:              proto.String(emoji),
			SenderTimestampMS: proto.Int64(time.Now().UnixMilli()),
		},
	}
}

// buildPollCreate builds a *waE2E.Message{PollCreationMessage} with a fresh
// 32-byte MessageSecret. SelectableCount is clamped to >=1 (T-06.1-07);
// empty options return an error so we don't ship a malformed poll.
func buildPollCreate(msg whatsapp.PollCreate) (*waE2E.Message, error) {
	if len(msg.Options) == 0 {
		return nil, fmt.Errorf("buildPollCreate: options must not be empty")
	}
	selectable := msg.SelectableCount
	if selectable < 1 {
		selectable = 1
	}
	if selectable > len(msg.Options) {
		selectable = len(msg.Options)
	}
	opts := make([]*waE2E.PollCreationMessage_Option, len(msg.Options))
	for i, o := range msg.Options {
		opts[i] = &waE2E.PollCreationMessage_Option{OptionName: proto.String(o)}
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("buildPollCreate: read random secret: %w", err)
	}
	return &waE2E.Message{
		PollCreationMessage: &waE2E.PollCreationMessage{
			Name:                   proto.String(msg.Name),
			Options:                opts,
			SelectableOptionsCount: proto.Uint32(uint32(selectable)),
			ContextInfo:            makeContextInfo(msg.ReplyTo, msg.Ephemeral),
		},
		MessageContextInfo: &waE2E.MessageContextInfo{
			MessageSecret: secret,
		},
	}, nil
}

// buildContactMessage builds a *waE2E.Message{ContactMessage} (D-04).
func buildContactMessage(msg whatsapp.ContactSend) *waE2E.Message {
	return &waE2E.Message{
		ContactMessage: &waE2E.ContactMessage{
			DisplayName: proto.String(msg.DisplayName),
			Vcard:       proto.String(msg.Vcard),
			ContextInfo: makeContextInfo(msg.ReplyTo, msg.Ephemeral),
		},
	}
}

// buildLocationMessage builds a *waE2E.Message{LocationMessage} (D-04).
func buildLocationMessage(msg whatsapp.LocationSend) *waE2E.Message {
	return &waE2E.Message{
		LocationMessage: &waE2E.LocationMessage{
			DegreesLatitude:  proto.Float64(msg.Latitude),
			DegreesLongitude: proto.Float64(msg.Longitude),
			Name:             proto.String(msg.Name),
			Address:          proto.String(msg.Address),
			ContextInfo:      makeContextInfo(msg.ReplyTo, msg.Ephemeral),
		},
	}
}

// mediaTypeToWhatsmeow maps a domain MediaType to the whatsmeow upload-key
// string. Stickers re-use MediaImage (whatsmeow's encryption key bucket
// covers both).
func mediaTypeToWhatsmeow(t whatsapp.MediaType) (whatsmeow.MediaType, error) {
	switch t {
	case whatsapp.MediaImage, whatsapp.MediaSticker:
		return whatsmeow.MediaImage, nil
	case whatsapp.MediaVideo:
		return whatsmeow.MediaVideo, nil
	case whatsapp.MediaAudio:
		return whatsmeow.MediaAudio, nil
	case whatsapp.MediaDocument:
		return whatsmeow.MediaDocument, nil
	default:
		return "", fmt.Errorf("unsupported media type %q", t.String())
	}
}
