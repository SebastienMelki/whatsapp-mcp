package whatsapp

import (
	"context"
	"errors"
	"time"

	"whatsapp-mcp/storage/messaging"
)

// handleMessage processes a live IncomingMessage translated by the adapter.
// The adapter already skipped SenderKeyDistributionMessage (Pitfall 5) and
// populated msg.Text (including the [Image]/[Video]/... label fallback via
// messageLabel). msg.Media is non-nil when the message carries downloadable media.
func (c *Client) handleMessage(msg IncomingMessage) {
	// Mint a correlation id at event ingress (D-5) and attach it to the
	// lifecycle ctx so every downstream webhook delivery log line carries
	// the same correlation_id attribute.
	ctx := WithCorrelationID(c.ctx, newCorrelationID())

	c.log.Debugf("Received message: %s from %s in %s",
		msg.ID, msg.SenderJID, msg.ChatJID)

	// Media metadata derived from the domain MediaRef.
	var mediaMetadata *messaging.MediaMetadata
	if msg.Media != nil {
		mediaMetadata = c.mediaMetadataFromRef(*msg.Media, false)
	}

	data := messageData{
		MessageID:   msg.ID,
		ChatJID:     msg.ChatJID,
		SenderJID:   msg.SenderJID,
		Text:        msg.Text,
		Timestamp:   msg.Timestamp,
		IsFromMe:    msg.IsFromMe,
		MessageType: msg.MessageType,
		PushName:    msg.PushName,
		IsGroup:     msg.IsGroup,
	}

	// skip saving poll-related messages
	if data.MessageType == "poll" {
		c.log.Debugf("Skipping poll message (not implemented)")
		return
	}

	if err := c.processMessageData(ctx, data); err != nil {
		return
	}

	if mediaMetadata != nil && msg.Media != nil {
		if err := c.msgRepo.SaveMediaMetadata(ctx, *mediaMetadata); err != nil {
			c.log.Errorf("Failed to save media metadata for %s: %v", msg.ID, err)
		} else {
			c.log.Debugf("Saved media metadata for %s: type=%s, size=%d, status=%s",
				msg.ID, mediaMetadata.MimeType, mediaMetadata.FileSize, mediaMetadata.DownloadStatus)

			if mediaMetadata.DownloadStatus == "pending" {
				c.log.Infof("Auto-downloading %s media (%d bytes) from %s",
					msg.Media.MediaType.String(), mediaMetadata.FileSize, msg.ID)

				// download asynchronously; use c.ctx so shutdown cancels in-flight downloads (T-02-05-02)
				ref := *msg.Media
				go func(meta *messaging.MediaMetadata, msgID string, ref MediaRef) {
					downloadCtx, cancel := context.WithTimeout(c.ctx, 60*time.Second)
					defer cancel()

					filePath, err := c.downloadMediaWithRetry(downloadCtx, ref, meta)
					if err != nil {
						c.log.Errorf("Failed to download media %s: %v", msgID, err)
						if errors.Is(err, ErrMediaExpired) {
							if dbErr := c.msgRepo.UpdateDownloadStatus(c.ctx, msgID, "expired", nil, err); dbErr != nil {
								c.log.Warnf("Failed to update download status for %s: %v", msgID, dbErr)
							}
						} else {
							if dbErr := c.msgRepo.UpdateDownloadStatus(c.ctx, msgID, "failed", nil, err); dbErr != nil {
								c.log.Warnf("Failed to update download status for %s: %v", msgID, dbErr)
							}
						}
					} else {
						if dbErr := c.msgRepo.UpdateDownloadStatus(c.ctx, msgID, "downloaded", &filePath, nil); dbErr != nil {
							c.log.Warnf("Failed to update download status for %s: %v", msgID, dbErr)
						}
					}
				}(mediaMetadata, msg.ID, ref)
			} else {
				c.log.Debugf("Skipping auto-download for %s media (%d bytes) from %s (status: %s)",
					msg.Media.MediaType.String(), mediaMetadata.FileSize, msg.ID, mediaMetadata.DownloadStatus)
			}
		}
	}

	// Emit webhook event if manager is configured
	if c.webhookManager != nil {
		chatPushName, chatContactName := c.getChatInfo(ctx, data.ChatJID, data.IsGroup, data.PushName)

		chatName := chatContactName
		if chatName == "" {
			chatName = chatPushName
		}

		var senderPushName, senderContactName string
		if !data.IsFromMe {
			senderPushName, senderContactName = c.getChatInfo(ctx, data.SenderJID, false, data.PushName)
		}

		msgWithNames := messaging.MessageWithNames{
			Message: messaging.Message{
				ID:          data.MessageID,
				ChatJID:     c.normalizeJID(ctx, data.ChatJID).String(),
				SenderJID:   c.normalizeJID(ctx, data.SenderJID).String(),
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

		if err := c.webhookManager.EmitMessageEvent(msgWithNames); err != nil {
			c.log.Errorf("Failed to emit webhook event: %v", err)
		}
	}
}
