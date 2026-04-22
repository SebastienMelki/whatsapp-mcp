package whatsapp

import (
	"context"
	"errors"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"

	"whatsapp-mcp/storage/messaging"
)

// handleMessage processes incoming messages from WhatsApp.
func (c *Client) handleMessage(evt *events.Message) {
	info := evt.Info
	ctx := c.ctx // use client lifecycle ctx — handler is called from whatsmeow's event bus (no ctx arg)

	c.log.Debugf("Received message: %s from %s in %s",
		info.ID, info.Sender, info.Chat)

	// skip internal protocol messages (encryption key distribution)
	if evt.Message.GetSenderKeyDistributionMessage() != nil {
		c.log.Debugf("Skipping sender key distribution message (internal protocol)")
		return
	}

	// extract media metadata (if exists)
	var mediaMetadata *messaging.MediaMetadata
	mediaType := getMediaTypeFromMessage(evt.Message)
	if mediaType != "" && mediaType != "vcard" && mediaType != "contact_array" {
		mediaMetadata = c.extractMediaMetadata(evt.Message, info.ID, false)
	}

	text := extractText(evt.Message)
	if text == "" {
		if evt.Message.GetImageMessage() != nil {
			text = "[Image]"
		} else if evt.Message.GetVideoMessage() != nil {
			text = "[Video]"
		} else if evt.Message.GetAudioMessage() != nil {
			text = "[Audio]"
		} else if evt.Message.GetDocumentMessage() != nil {
			text = "[Document]"
		} else if evt.Message.GetStickerMessage() != nil {
			text = "[Sticker]"
		} else if evt.Message.GetContactMessage() != nil || evt.Message.GetContactsArrayMessage() != nil {
			text = "[Contact]"
		} else if evt.Message.GetLocationMessage() != nil || evt.Message.GetLiveLocationMessage() != nil {
			text = "[Location]"
		} else if evt.Message.GetReactionMessage() != nil || evt.Message.GetEncReactionMessage() != nil {
			text = "[Reaction]"
		} else if evt.Message.GetProtocolMessage() != nil {
			text = "[Protocol]"
		} else {
			// log the actual message for debugging truly unknown types
			c.log.Warnf("unknown message type: %v", evt.Message)
			text = "[Unknown message type]"
		}
	}

	data := messageData{
		MessageID:   info.ID,
		ChatJID:     info.Chat,
		SenderJID:   info.Sender,
		Text:        text,
		Timestamp:   info.Timestamp,
		IsFromMe:    info.IsFromMe,
		MessageType: c.getMessageType(evt.Message),
		PushName:    info.PushName,
		IsGroup:     info.Chat.Server == "g.us",
	}

	// skip saving poll-related messages
	if data.MessageType == "poll" {
		c.log.Debugf("Skipping poll message (not implemented)")
		return
	}

	if err := c.processMessageData(ctx, data); err != nil {
		return
	}

	if mediaMetadata != nil {
		if err := c.msgRepo.SaveMediaMetadata(ctx, *mediaMetadata); err != nil {
			c.log.Errorf("Failed to save media metadata for %s: %v", info.ID, err)
		} else {
			c.log.Debugf("Saved media metadata for %s: type=%s, size=%d, status=%s",
				info.ID, mediaMetadata.MimeType, mediaMetadata.FileSize, mediaMetadata.DownloadStatus)

			// should auto-download?
			if mediaMetadata.DownloadStatus == "pending" {
				c.log.Infof("Auto-downloading %s media (%d bytes) from %s",
					mediaType, mediaMetadata.FileSize, info.ID)

				// download asynchronously to avoid blocking message processing
				// use c.ctx so shutdown cancels in-flight downloads (T-02-05-02)
				go func(meta *messaging.MediaMetadata, msgID string) {
					downloadCtx, cancel := context.WithTimeout(c.ctx, 60*time.Second)
					defer cancel()

					filePath, err := c.downloadMediaWithRetry(downloadCtx, evt.Message, meta)
					if err != nil {
						c.log.Errorf("Failed to download media %s: %v", msgID, err)
						// update status based on error type
						if errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith404) ||
							errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith410) {
							if dbErr := c.msgRepo.UpdateDownloadStatus(c.ctx, msgID, "expired", nil, err); dbErr != nil {
								c.log.Warnf("Failed to update download status for %s: %v", msgID, dbErr)
							}
						} else {
							if dbErr := c.msgRepo.UpdateDownloadStatus(c.ctx, msgID, "failed", nil, err); dbErr != nil {
								c.log.Warnf("Failed to update download status for %s: %v", msgID, dbErr)
							}
						}
					} else {
						// update status with file path on success
						if dbErr := c.msgRepo.UpdateDownloadStatus(c.ctx, msgID, "downloaded", &filePath, nil); dbErr != nil {
							c.log.Warnf("Failed to update download status for %s: %v", msgID, dbErr)
						}
					}
				}(mediaMetadata, info.ID)
			} else {
				c.log.Debugf("Skipping auto-download for %s media (%d bytes) from %s (status: %s)",
					mediaType, mediaMetadata.FileSize, info.ID, mediaMetadata.DownloadStatus)
			}
		}
	}

	// Emit webhook event if manager is configured
	if c.webhookManager != nil {
		// Get chat names for context
		chatPushName, chatContactName := c.getChatInfo(ctx, data.ChatJID, data.IsGroup, data.PushName)

		// Determine the chat name to use (prefer contact name, fallback to push name)
		chatName := chatContactName
		if chatName == "" {
			chatName = chatPushName
		}

		// For sender, get their info if not from me
		var senderPushName, senderContactName string
		if !data.IsFromMe {
			senderPushName, senderContactName = c.getChatInfo(ctx, data.SenderJID, false, data.PushName)
		}

		msgWithNames := messaging.MessageWithNames{
			Message: messaging.Message{
				ID:          data.MessageID,
				ChatJID:     c.normalizeJID(data.ChatJID),
				SenderJID:   c.normalizeJID(data.SenderJID),
				Text:        data.Text,
				Timestamp:   data.Timestamp,
				IsFromMe:    data.IsFromMe,
				MessageType: data.MessageType,
			},
			ChatName:          chatName,
			SenderPushName:    senderPushName,
			SenderContactName: senderContactName,
			MediaMetadata:     mediaMetadata,
		}

		// Emit webhook event (already non-blocking via worker queue)
		if err := c.webhookManager.EmitMessageEvent(msgWithNames); err != nil {
			c.log.Errorf("Failed to emit webhook event: %v", err)
		}
	}
}

// extractText extracts text content from a WhatsApp message.
// It checks extended text first, then plain text, then media captions.
func extractText(msg *waE2E.Message) string {
	if msg == nil {
		return ""
	}

	// check for extended text message first (replies, URLs, etc.)
	if extended := msg.GetExtendedTextMessage(); extended != nil {
		return extended.GetText()
	}

	// fall back to plain conversation text
	if text := msg.GetConversation(); text != "" {
		return text
	}

	// image caption
	if img := msg.GetImageMessage(); img != nil {
		return img.GetCaption()
	}

	// video caption
	if vid := msg.GetVideoMessage(); vid != nil {
		return vid.GetCaption()
	}

	// document caption
	if doc := msg.GetDocumentMessage(); doc != nil {
		return doc.GetCaption()
	}

	return ""
}

// getTypeFromMessage returns the high-level message type.
// Possible values are text, media, reaction, poll, or unknown.
func (c *Client) getTypeFromMessage(msg *waE2E.Message) string {
	if msg == nil {
		return "unknown"
	}

	switch {
	case msg.ViewOnceMessage != nil:
		return c.getTypeFromMessage(msg.ViewOnceMessage.Message)
	case msg.ViewOnceMessageV2 != nil:
		return c.getTypeFromMessage(msg.ViewOnceMessageV2.Message)
	case msg.ViewOnceMessageV2Extension != nil:
		return c.getTypeFromMessage(msg.ViewOnceMessageV2Extension.Message)
	case msg.EphemeralMessage != nil:
		return c.getTypeFromMessage(msg.EphemeralMessage.Message)
	case msg.DocumentWithCaptionMessage != nil:
		return c.getTypeFromMessage(msg.DocumentWithCaptionMessage.Message)
	case msg.ReactionMessage != nil, msg.EncReactionMessage != nil:
		return "reaction"
	// TODO: implement poll parse and poll update message events
	case msg.PollCreationMessage != nil, msg.PollCreationMessageV3 != nil, msg.PollUpdateMessage != nil:
		return "poll"
	case getMediaTypeFromMessage(msg) != "":
		return "media"
	case msg.Conversation != nil, msg.ExtendedTextMessage != nil, msg.ProtocolMessage != nil:
		return "text"
	default:
		c.log.Warnf("unknown message type: %v", msg)
		return "unknown"
	}
}

// getMessageType returns a user-friendly message type string.
// For media messages, it returns the specific media type instead of just "media".
func (c *Client) getMessageType(msg *waE2E.Message) string {
	msgType := c.getTypeFromMessage(msg)

	// If it's media, return the specific media type
	if msgType == "media" {
		mediaType := getMediaTypeFromMessage(msg)
		if mediaType != "" {
			return mediaType
		}
	}

	return msgType
}
