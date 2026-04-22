package whatsapp

import (
	"context"
	"errors"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	waHistorySync "go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"whatsapp-mcp/storage/messaging"
)

// parseHistoryMessage parses a WebMessageInfo from history sync into messageData.
// It returns nil if the message cannot be parsed.
func (c *Client) parseHistoryMessage(chatJID types.JID, msg *waWeb.WebMessageInfo, pushNameMap map[string]string) *messageData {
	// try ParseWebMessage first
	parsedMsg, parseErr := c.wa.ParseWebMessage(chatJID, msg)
	if parseErr == nil {
		// successfully parsed - use the parsed info
		info := parsedMsg.Info

		// get push name from parsed message or pushNameMap
		pushName := info.PushName
		if pushName == "" {
			pushName = pushNameMap[info.Sender.String()]
		}

		text := extractText(msg.GetMessage())
		if text == "" {
			message := msg.GetMessage()
			// skip nil messages (can happen with deleted or corrupted messages, idk TODO: check)
			if message == nil {
				c.log.Debugf("Skipping nil message in history")
				return nil
			}
			if message.GetImageMessage() != nil {
				text = "[Image]"
			} else if message.GetVideoMessage() != nil {
				text = "[Video]"
			} else if message.GetAudioMessage() != nil {
				text = "[Audio]"
			} else if message.GetDocumentMessage() != nil {
				text = "[Document]"
			} else if message.GetStickerMessage() != nil {
				text = "[Sticker]"
			} else if message.GetContactMessage() != nil || message.GetContactsArrayMessage() != nil {
				text = "[Contact]"
			} else if message.GetLocationMessage() != nil || message.GetLiveLocationMessage() != nil {
				text = "[Location]"
			} else if message.GetReactionMessage() != nil || message.GetEncReactionMessage() != nil {
				text = "[Reaction]"
			} else if message.GetProtocolMessage() != nil {
				text = "[Protocol]"
			} else {
				c.log.Warnf("unknown message type in history: %v", message)
				text = "[Unknown message type]"
			}
		}

		return &messageData{
			MessageID:   info.ID,
			ChatJID:     chatJID,
			SenderJID:   info.Sender,
			Text:        text,
			Timestamp:   info.Timestamp,
			IsFromMe:    info.IsFromMe,
			MessageType: c.getMessageType(msg.GetMessage()),
			PushName:    pushName,
			IsGroup:     chatJID.Server == "g.us",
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

	// determine sender JID
	var senderJID types.JID
	if fromMe {
		senderJID = *c.wa.Store.ID
	} else if key.GetParticipant() != "" {
		var err error
		senderJID, err = types.ParseJID(key.GetParticipant())
		if err != nil {
			c.log.Debugf("Failed to parse participant JID: %v", err)
			return nil
		}
	} else {
		// DM
		var err error
		senderJID, err = types.ParseJID(key.GetRemoteJID())
		if err != nil {
			c.log.Debugf("Failed to parse remote JID: %v", err)
			return nil
		}
	}

	// get push name from WebMessageInfo or from pushNameMap
	pushName := msg.GetPushName()
	if pushName == "" {
		pushName = pushNameMap[senderJID.String()]
	}

	text := extractText(msg.GetMessage())
	if text == "" {
		text = "[Media or unknown]"
	}

	return &messageData{
		MessageID:   messageID,
		ChatJID:     chatJID,
		SenderJID:   senderJID,
		Text:        text,
		Timestamp:   timestamp,
		IsFromMe:    fromMe,
		MessageType: c.getMessageType(msg.GetMessage()),
		PushName:    pushName,
		IsGroup:     chatJID.Server == "g.us",
	}
}

func (c *Client) handleHistorySync(evt *events.HistorySync) {
	// check if this is an ON_DEMAND sync
	isOnDemand := evt.Data.GetSyncType() == waHistorySync.HistorySync_ON_DEMAND
	if isOnDemand {
		c.log.Infof("Received ON_DEMAND history sync: %d conversations", len(evt.Data.GetConversations()))
	} else {
		c.log.Infof("Starting history sync: %d conversations to process", len(evt.Data.GetConversations()))
	}

	// use c.ctx throughout history sync — it's a background operation that must
	// stop when the client shuts down (T-02-05-02 mitigation)
	ctx := c.ctx

	pushNameMap, err := c.msgRepo.LoadAllPushNames(ctx)
	if err != nil {
		c.log.Errorf("Failed to load existing push names: %v", err)
		pushNameMap = make(map[string]string)
	}
	existingCount := len(pushNameMap)

	// add new push names from this HistorySync event
	newPushNames := make(map[string]string)
	for _, pushname := range evt.Data.GetPushnames() {
		if pushname.GetPushname() != "" && pushname.GetPushname() != "-" {
			jid := pushname.GetID()
			pushNameMap[jid] = pushname.GetPushname()
			newPushNames[jid] = pushname.GetPushname()
		}
	}

	// save new push names to database
	if len(newPushNames) > 0 {
		if err := c.msgRepo.SavePushNames(ctx, newPushNames); err != nil {
			c.log.Errorf("Failed to save push names to database: %v", err)
		} else {
			c.log.Infof("Saved %d new push names to database (total: %d)", len(newPushNames), len(pushNameMap))
		}
	} else {
		c.log.Infof("No new push names in this HistorySync event (using %d existing from database)", existingCount)
	}

	var allMessages []messaging.Message
	var allMediaMetadata []messaging.MediaMetadata
	chatMap := make(map[string]*messaging.Chat)    // track chats by canonical JID
	additionalPushNames := make(map[string]string) // collect push names from messages

	for idx, conv := range evt.Data.GetConversations() {
		chatJID, err := types.ParseJID(conv.GetID())
		if err != nil {
			c.log.Errorf("Failed to parse JID: %v", err)
			continue
		}

		c.log.Infof("Processing chat [%d/%d]: %s (%d messages)",
			idx+1, len(evt.Data.GetConversations()),
			chatJID.String(), len(conv.GetMessages()))

		for _, histMsg := range conv.GetMessages() {
			msg := histMsg.GetMessage()
			if msg == nil {
				continue
			}

			// skip internal protocol messages (encryption key distribution)
			if msg.GetMessage().GetSenderKeyDistributionMessage() != nil {
				continue
			}

			// parse message using helper function
			msgData := c.parseHistoryMessage(chatJID, msg, pushNameMap)
			if msgData == nil {
				c.log.Debugf("Failed to parse message, skipping")
				continue
			}

			// skip saving poll-related messages
			if msgData.MessageType == "poll" {
				continue
			}

			// extract media metadata from history message (if exists)
			actualMessage := msg.GetMessage()
			if actualMessage != nil {
				mediaType := getMediaTypeFromMessage(actualMessage)
				if mediaType != "" && mediaType != "vcard" && mediaType != "contact_array" {
					mediaMetadata := c.extractMediaMetadata(actualMessage, msgData.MessageID, true)
					if mediaMetadata != nil {
						allMediaMetadata = append(allMediaMetadata, *mediaMetadata)
					}
				}
			}

			// normalize JIDs to canonical format
			normalizedChatJID := c.normalizeJID(msgData.ChatJID)
			normalizedSenderJID := c.normalizeJID(msgData.SenderJID)

			// collect push name for later saving. Prefer the first
			// authoritative per-message PushName we see for a given sender;
			// only fall back to the contact-store lookup when PushName is
			// empty. This avoids a last-write-wins overwrite where a weaker
			// contact-store fallback from a later iteration would clobber an
			// authoritative PushName from an earlier message of the same
			// sender in the same history batch.
			if !msgData.IsFromMe {
				jid := msgData.SenderJID.String()
				if _, already := additionalPushNames[jid]; !already {
					if msgData.PushName != "" {
						additionalPushNames[jid] = msgData.PushName
					} else if sn := c.getSenderPushName(ctx, msgData.SenderJID, msgData.PushName, msgData.IsGroup, msgData.IsFromMe); sn != "" {
						additionalPushNames[jid] = sn
					}
				}
			}

			// track chat for batch saving
			if normalizedChatJID != "" {
				existingChat, exists := chatMap[normalizedChatJID]
				if exists {
					// update last message time if newer
					if msgData.Timestamp.After(existingChat.LastMessageTime) {
						existingChat.LastMessageTime = msgData.Timestamp
					}
				} else {
					// create new chat entry (will be saved in batch later)
					chatPushName, chatContactName := c.getChatInfo(ctx, msgData.ChatJID, msgData.IsGroup, msgData.PushName)
					chatMap[normalizedChatJID] = &messaging.Chat{
						JID:             normalizedChatJID,
						PushName:        chatPushName,
						ContactName:     chatContactName,
						LastMessageTime: msgData.Timestamp,
						IsGroup:         msgData.IsGroup,
					}
				}
			}

			// add message to batch
			allMessages = append(allMessages, messaging.Message{
				ID:          msgData.MessageID,
				ChatJID:     normalizedChatJID,
				SenderJID:   normalizedSenderJID,
				Text:        msgData.Text,
				Timestamp:   msgData.Timestamp,
				IsFromMe:    msgData.IsFromMe,
				MessageType: msgData.MessageType,
			})
		}
	}

	// save chats BEFORE messages (for foreign key constraint)
	if len(chatMap) > 0 {
		c.log.Infof("Updating %d chat names from history sync", len(chatMap))
		for _, chat := range chatMap {
			if err := c.msgRepo.SaveChat(ctx, *chat); err != nil {
				c.log.Warnf("Failed to update chat %s: %v", chat.JID, err)
			}
		}
	}

	if len(allMessages) > 0 {
		c.log.Infof("Saving %d messages from history sync", len(allMessages))

		if err := c.msgRepo.SaveBulk(ctx, allMessages); err != nil {
			c.log.Errorf("Failed to save bulk messages: %v", err)
			return
		}

		c.log.Infof("History sync complete: %d chats updated, %d messages saved",
			len(chatMap), len(allMessages))
	}

	if len(allMediaMetadata) > 0 {
		c.log.Infof("Saving %d media metadata records from history sync", len(allMediaMetadata))

		savedCount := 0
		pendingDownloads := []messaging.MediaMetadata{}

		for _, mediaMetadata := range allMediaMetadata {
			if err := c.msgRepo.SaveMediaMetadata(ctx, mediaMetadata); err != nil {
				c.log.Warnf("Failed to save media metadata for %s: %v", mediaMetadata.MessageID, err)
			} else {
				savedCount++
				// collect media that needs auto-download
				if mediaMetadata.DownloadStatus == "pending" {
					pendingDownloads = append(pendingDownloads, mediaMetadata)
				}
			}
		}

		c.log.Infof("Saved %d/%d media metadata records", savedCount, len(allMediaMetadata))

		// trigger async downloads for pending media (if enabled)
		if len(pendingDownloads) > 0 {
			if c.mediaConfig.AutoDownloadFromHistory {
				c.log.Infof("Triggering downloads for %d media files from history sync", len(pendingDownloads))
			} else {
				c.log.Infof("Skipping auto-download for %d history media files (MEDIA_AUTO_DOWNLOAD_FROM_HISTORY=false)", len(pendingDownloads))
			}
		}

		if len(pendingDownloads) > 0 && c.mediaConfig.AutoDownloadFromHistory {
			// build message lookup map once (O(M) instead of O(N*M))
			messageByID := make(map[string]*waE2E.Message)
			for _, conv := range evt.Data.GetConversations() {
				for _, histMsg := range conv.GetMessages() {
					msg := histMsg.GetMessage()
					if msg == nil {
						continue
					}
					key := msg.GetKey()
					if key == nil {
						continue
					}
					id := key.GetID()
					if id == "" {
						continue
					}
					actualMessage := msg.GetMessage()
					if actualMessage == nil {
						continue
					}
					messageByID[id] = actualMessage
				}
			}

			// Build a production downloader closure that captures the existing
			// message-lookup + status-update + error-classification logic.
			// All logging (including whatsmeow-interface-typed c.log calls) stays HERE,
			// at the call site, so the pool helper itself remains whatsmeow-free
			// (CLAUDE.md §WhatsApp library isolation).
			downloader := func(ctx context.Context, meta *messaging.MediaMetadata) error {
				actualMessage, ok := messageByID[meta.MessageID]
				if !ok || actualMessage == nil {
					c.log.Warnf("Could not find message %s for download", meta.MessageID)
					return nil
				}

				// check if context was cancelled before starting download
				select {
				case <-ctx.Done():
					c.log.Debugf("Context cancelled before downloading %s", meta.MessageID)
					return ctx.Err()
				default:
				}

				downloadCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
				defer cancel()

				filePath, err := c.downloadMediaWithRetry(downloadCtx, actualMessage, meta)
				if err != nil {
					c.log.Errorf("Failed to download history media %s: %v", meta.MessageID, err)
					if errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith404) ||
						errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith410) {
						if dbErr := c.msgRepo.UpdateDownloadStatus(c.ctx, meta.MessageID, "expired", nil, err); dbErr != nil {
							c.log.Warnf("Failed to update download status for %s: %v", meta.MessageID, dbErr)
						}
					} else {
						if dbErr := c.msgRepo.UpdateDownloadStatus(c.ctx, meta.MessageID, "failed", nil, err); dbErr != nil {
							c.log.Warnf("Failed to update download status for %s: %v", meta.MessageID, dbErr)
						}
					}
					return err
				}
				if dbErr := c.msgRepo.UpdateDownloadStatus(c.ctx, meta.MessageID, "downloaded", &filePath, nil); dbErr != nil {
					c.log.Warnf("Failed to update download status for %s: %v", meta.MessageID, dbErr)
				}
				c.log.Infof("Downloaded history media %s successfully", meta.MessageID)
				return nil
			}

			// Convert []messaging.MediaMetadata to []*messaging.MediaMetadata once so the
			// downloader closure can take a pointer (avoids per-iteration struct copy).
			items := make([]*messaging.MediaMetadata, len(pendingDownloads))
			for i := range pendingDownloads {
				items[i] = &pendingDownloads[i]
			}

			succeeded, failed := downloadWithPool(c.ctx, items, c.mediaConfig.HistoryDownloadWorkers, downloader)
			c.log.Infof("Completed history media downloads: %d succeeded, %d failed (of %d)", succeeded, failed, len(items))
		}
	}

	// save additional push names collected from messages
	if len(additionalPushNames) > 0 {
		if err := c.msgRepo.SavePushNames(ctx, additionalPushNames); err != nil {
			c.log.Errorf("Failed to save additional push names: %v", err)
		} else {
			c.log.Infof("Saved %d additional push names from messages", len(additionalPushNames))
		}
	}

	// signal waiting synchronous requests for ON_DEMAND syncs
	if isOnDemand {
		c.historySyncMux.Lock()
		for _, conv := range evt.Data.GetConversations() {
			chatJID, err := types.ParseJID(conv.GetID())
			if err != nil {
				continue
			}
			normalizedJID := c.normalizeJID(chatJID)
			if syncChan, exists := c.historySyncChans[normalizedJID]; exists {
				select {
				case syncChan <- true:
					c.log.Debugf("Signaled completion for chat %s", normalizedJID)
				default:
				}
				delete(c.historySyncChans, normalizedJID)
			}
		}
		c.historySyncMux.Unlock()
	}
}

// downloadWithPool runs `download` concurrently over `items`. It returns the
// count of successful and failed invocations.
//
// This helper is deliberately PURE: no receiver, no logger, no whatsmeow
// imports — keeping the whatsmeow library isolated to the adapter package
// per CLAUDE.md §WhatsApp library isolation. All logging is the caller's
// responsibility (via the `download` closure or post-call at the call site).
//
// D-17: this helper bounds concurrency to `workers` via a `chan struct{}`
// semaphore. Task 2's TestHistoryDownloadPool_RespectsPoolSize validates the
// bound under `-race`.
func downloadWithPool(
	ctx context.Context,
	items []*messaging.MediaMetadata,
	workers int,
	download func(context.Context, *messaging.MediaMetadata) error,
) (succeeded, failed int) {
	if len(items) == 0 {
		return 0, 0
	}

	if workers < 1 {
		workers = 1
	}

	var (
		wg sync.WaitGroup
		mu sync.Mutex // guards succeeded/failed counters
	)
	sem := make(chan struct{}, workers) // D-17: bound concurrency

	for _, meta := range items {
		// Respect context cancellation between dispatches.
		select {
		case <-ctx.Done():
			wg.Wait()
			return succeeded, failed
		default:
		}

		wg.Add(1)
		sem <- struct{}{} // Blocks when `workers` downloads are already in flight.
		go func(m *messaging.MediaMetadata) {
			defer wg.Done()
			defer func() { <-sem }()
			if err := download(ctx, m); err != nil {
				mu.Lock()
				failed++
				mu.Unlock()
				return
			}
			mu.Lock()
			succeeded++
			mu.Unlock()
		}(meta)
	}

	wg.Wait()
	return succeeded, failed
}
