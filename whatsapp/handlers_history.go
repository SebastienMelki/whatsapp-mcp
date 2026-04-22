package whatsapp

import (
	"context"
	"errors"
	"sync"
	"time"

	"whatsapp-mcp/storage/messaging"
)

// handleHistorySync processes a translated HistorySyncBatch. Each message in
// batch.Conversations carries its own Media *MediaRef attached by the adapter
// (Pitfall 3 — no shared messageByID map crosses the domain boundary).
func (c *Client) handleHistorySync(batch HistorySyncBatch) {
	if batch.IsOnDemand {
		c.log.Infof("Received ON_DEMAND history sync: %d conversations", len(batch.Conversations))
	} else {
		c.log.Infof("Starting history sync: %d conversations to process", len(batch.Conversations))
	}

	// use c.ctx throughout history sync — it's a background operation that must
	// stop when the client shuts down (T-02-05-02 mitigation). Mint a
	// correlation id at ingress (D-5) so every log line for this batch shares
	// a traceable identifier.
	ctx := WithCorrelationID(c.ctx, newCorrelationID())

	pushNameMap, err := c.msgRepo.LoadAllPushNames(ctx)
	if err != nil {
		c.log.Errorf("Failed to load existing push names: %v", err)
		pushNameMap = make(map[string]string)
	}
	existingCount := len(pushNameMap)

	// merge push names from this batch into the map and collect new ones for saving
	newPushNames := make(map[string]string)
	for jid, name := range batch.PushNames {
		pushNameMap[jid] = name
		newPushNames[jid] = name
	}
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
	// refByMessageID lets the auto-download pool recover a MediaRef per message without
	// re-walking the whole batch (kept domain-local — no whatsmeow types).
	refByMessageID := make(map[string]MediaRef)
	chatMap := make(map[string]*messaging.Chat)    // track chats by canonical JID
	additionalPushNames := make(map[string]string) // collect push names from messages

	for idx, conv := range batch.Conversations {
		c.log.Infof("Processing chat [%d/%d]: %s (%d messages)",
			idx+1, len(batch.Conversations),
			conv.ChatJID.String(), len(conv.Messages))

		for _, m := range conv.Messages {
			// skip saving poll-related messages
			if m.MessageType == "poll" {
				continue
			}

			// extract media metadata from domain MediaRef (if present)
			if m.Media != nil {
				meta := c.mediaMetadataFromRef(*m.Media, true)
				if meta != nil {
					allMediaMetadata = append(allMediaMetadata, *meta)
					refByMessageID[m.ID] = *m.Media
				}
			}

			// normalize JIDs to canonical format
			normalizedChatJID := c.normalizeJID(ctx, m.ChatJID).String()
			normalizedSenderJID := c.normalizeJID(ctx, m.SenderJID).String()

			// collect push name for later saving. Prefer the first authoritative
			// per-message PushName we see for a given sender; only fall back to
			// the contact-store lookup when PushName is empty.
			if !m.IsFromMe {
				jid := m.SenderJID.String()
				if _, already := additionalPushNames[jid]; !already {
					if m.PushName != "" {
						additionalPushNames[jid] = m.PushName
					} else if sn := c.getSenderPushName(ctx, m.SenderJID, m.PushName, m.IsGroup, m.IsFromMe); sn != "" {
						additionalPushNames[jid] = sn
					}
				}
			}

			// track chat for batch saving
			if normalizedChatJID != "" {
				existingChat, exists := chatMap[normalizedChatJID]
				if exists {
					if m.Timestamp.After(existingChat.LastMessageTime) {
						existingChat.LastMessageTime = m.Timestamp
					}
				} else {
					chatPushName, chatContactName := c.getChatInfo(ctx, m.ChatJID, m.IsGroup, m.PushName)
					chatMap[normalizedChatJID] = &messaging.Chat{
						JID:             normalizedChatJID,
						PushName:        chatPushName,
						ContactName:     chatContactName,
						LastMessageTime: m.Timestamp,
						IsGroup:         m.IsGroup,
					}
				}
			}

			allMessages = append(allMessages, messaging.Message{
				ID:          m.ID,
				ChatJID:     normalizedChatJID,
				SenderJID:   normalizedSenderJID,
				Text:        m.Text,
				Timestamp:   m.Timestamp,
				IsFromMe:    m.IsFromMe,
				MessageType: m.MessageType,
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
				if mediaMetadata.DownloadStatus == "pending" {
					pendingDownloads = append(pendingDownloads, mediaMetadata)
				}
			}
		}

		c.log.Infof("Saved %d/%d media metadata records", savedCount, len(allMediaMetadata))

		if len(pendingDownloads) > 0 {
			if c.mediaConfig.AutoDownloadFromHistory {
				c.log.Infof("Triggering downloads for %d media files from history sync", len(pendingDownloads))
			} else {
				c.log.Infof("Skipping auto-download for %d history media files (MEDIA_AUTO_DOWNLOAD_FROM_HISTORY=false)", len(pendingDownloads))
			}
		}

		if len(pendingDownloads) > 0 && c.mediaConfig.AutoDownloadFromHistory {
			// Build a production downloader closure that uses the domain MediaRef
			// map. All logging stays at the call site per CLAUDE.md
			// §WhatsApp library isolation; the pool helper itself is pure.
			downloader := func(ctx context.Context, meta *messaging.MediaMetadata) error {
				ref, ok := refByMessageID[meta.MessageID]
				if !ok {
					c.log.Warnf("Could not find media ref for %s", meta.MessageID)
					return nil
				}

				select {
				case <-ctx.Done():
					c.log.Debugf("Context cancelled before downloading %s", meta.MessageID)
					return ctx.Err()
				default:
				}

				downloadCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
				defer cancel()

				filePath, err := c.downloadMediaWithRetry(downloadCtx, ref, meta)
				if err != nil {
					c.log.Errorf("Failed to download history media %s: %v", meta.MessageID, err)
					if errors.Is(err, ErrMediaExpired) {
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

	// MSG-13 backstop drain (D-02): history sync is the second trigger for
	// draining orphan edit/revoke/reaction rows — a mutation received days
	// before its target message lands gets applied here as soon as the
	// target shows up in this batch. Cheap: O(pending_mutations) and each
	// entry is one indexed lookup.
	c.drainAllApplicablePendingMutations(ctx)

	// signal waiting synchronous requests for ON_DEMAND syncs
	if batch.IsOnDemand {
		c.historySyncMux.Lock()
		for _, conv := range batch.Conversations {
			normalized := c.normalizeJID(ctx, conv.ChatJID).String()
			if syncChan, exists := c.historySyncChans[normalized]; exists {
				select {
				case syncChan <- true:
					c.log.Debugf("Signaled completion for chat %s", normalized)
				default:
				}
				delete(c.historySyncChans, normalized)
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
// semaphore. TestHistoryDownloadPool_RespectsPoolSize validates the bound
// under `-race`.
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
		select {
		case <-ctx.Done():
			wg.Wait()
			return succeeded, failed
		default:
		}

		wg.Add(1)
		sem <- struct{}{}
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
