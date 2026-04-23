package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"whatsapp-mcp/storage/messaging"

	"github.com/mark3labs/mcp-go/mcp"
)

// getDisplayName returns the best available name for a chat
// Priority: ContactName > PushName > JID
func getDisplayName(chat messaging.Chat) string {
	if chat.ContactName != "" {
		return chat.ContactName
	}
	if chat.PushName != "" {
		return chat.PushName
	}
	return chat.JID
}

// getSenderDisplayName returns the best available name for a message sender
// Priority: ContactName > PushName > JID
func getSenderDisplayName(msg messaging.MessageWithNames) string {
	if msg.SenderContactName != "" {
		return msg.SenderContactName
	}
	if msg.SenderPushName != "" {
		return msg.SenderPushName
	}
	return msg.SenderJID
}

// toLocalTime converts a UTC timestamp to the configured timezone.
func (m *MCPServer) toLocalTime(t time.Time) time.Time {
	return t.In(m.timezone)
}

// formatDateTime formats a timestamp in the configured timezone for date and time display.
func (m *MCPServer) formatDateTime(t time.Time) string {
	return m.toLocalTime(t).Format("2006-01-02 15:04:05")
}

// formatTime formats a timestamp in the configured timezone for time-only display.
func (m *MCPServer) formatTime(t time.Time) string {
	return m.toLocalTime(t).Format("15:04:05")
}

// parseTimestamp converts an ISO 8601 timestamp string to time.Time in the server's timezone.
// It supports the formats: "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02".
func (m *MCPServer) parseTimestamp(timestampStr string) (time.Time, error) {
	formats := []string{
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}

	for _, format := range formats {
		if t, err := time.ParseInLocation(format, timestampStr, m.timezone); err == nil {
			return t, nil
		}
	}

	return time.Time{}, fmt.Errorf("invalid timestamp format: %s (expected ISO 8601 like '2006-01-02T15:04:05' or '2006-01-02')", timestampStr)
}

// detectPatternType determines whether a search query should use GLOB matching.
// It returns true if the query contains glob wildcards: * ? [
func detectPatternType(query string) bool {
	return strings.ContainsAny(query, "*?[")
}

// formatFileSize converts bytes to a human-readable size string.
func formatFileSize(bytes int64) string {
	const (
		KB = 1024
		MB = KB * 1024
		GB = MB * 1024
	)

	if bytes >= GB {
		return fmt.Sprintf("%.2f GB", float64(bytes)/float64(GB))
	} else if bytes >= MB {
		return fmt.Sprintf("%.2f MB", float64(bytes)/float64(MB))
	} else if bytes >= KB {
		return fmt.Sprintf("%.2f KB", float64(bytes)/float64(KB))
	}
	return fmt.Sprintf("%d B", bytes)
}

// formatDimensions returns a formatted dimensions string from width and height.
func formatDimensions(width, height *int) string {
	if width != nil && height != nil {
		return fmt.Sprintf("%dx%d", *width, *height)
	}
	return ""
}

// formatDuration converts seconds to MM:SS format.
func formatDuration(seconds *int) string {
	if seconds == nil {
		return ""
	}
	s := *seconds
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// handleListChats handles the list_chats tool request.
func (m *MCPServer) handleListChats(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	// get limit parameter with default
	limit := request.GetFloat("limit", 50.0)
	if limit > 100 {
		limit = 100
	}

	// query database
	chats, err := m.msgRepo.ListChats(ctx, int(limit))
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to list chats: %v", err)), nil
	}

	// format response
	var result strings.Builder
	fmt.Fprintf(&result, "Found %d chats:\n\n", len(chats))

	for i, chat := range chats {
		chatType := "DM"
		if chat.IsGroup {
			chatType = "Group"
		}

		jid := chat.JID
		displayName := getDisplayName(chat)
		fmt.Fprintf(&result, "%d. [%s] %s\n", i+1, chatType, displayName)
		fmt.Fprintf(&result, "   JID: %s\n", jid)
		if chat.ContactName != "" && chat.PushName != "" && chat.ContactName != chat.PushName {
			fmt.Fprintf(&result, "   (Contact: %s, Push: %s)\n", chat.ContactName, chat.PushName)
		}
		fmt.Fprintf(&result, "   Last message: %s\n", m.formatDateTime(chat.LastMessageTime))
		if chat.UnreadCount > 0 {
			fmt.Fprintf(&result, "   Unread: %d\n", chat.UnreadCount)
		}
		result.WriteString("\n")
	}

	return mcp.NewToolResultText(result.String()), nil
}

// appendMessageEnrichments writes Phase-5 optional fields (reactions,
// edit_count, quoted_message_id, view-once / ephemeral flags) for a message
// after the existing formatted lines. The output is strictly additive:
// when none of the fields are present, no bytes are written — preserving
// the prior byte-for-byte format the MCP handler tests depend on (D-07).
func (m *MCPServer) appendMessageEnrichments(ctx context.Context, result *strings.Builder, msg messaging.MessageWithNames, indent string) {
	// 1. reactions summary: group by emoji, emit "emoji×N" pairs.
	reactions, err := m.msgRepo.GetReactionsForMessage(ctx, msg.ID)
	if err == nil && len(reactions) > 0 {
		counts := map[string]int{}
		order := []string{}
		for _, r := range reactions {
			if _, seen := counts[r.Emoji]; !seen {
				order = append(order, r.Emoji)
			}
			counts[r.Emoji]++
		}
		var parts []string
		for _, emoji := range order {
			if counts[emoji] > 1 {
				parts = append(parts, fmt.Sprintf("%s×%d", emoji, counts[emoji]))
			} else {
				parts = append(parts, emoji)
			}
		}
		fmt.Fprintf(result, "%sReactions: %s\n", indent, strings.Join(parts, " "))
	}

	// 2. edit history — show last edit timestamp + count.
	edits, err := m.msgRepo.GetEditHistory(ctx, msg.ID)
	if err == nil && len(edits) > 0 {
		last := edits[len(edits)-1]
		fmt.Fprintf(result, "%sEdited: %s (edited %d time", indent, m.formatDateTime(last.EditedAt), len(edits))
		if len(edits) != 1 {
			result.WriteString("s")
		}
		result.WriteString(")\n")
	}

	// 3. quoted message pointer.
	if msg.QuotedMessageID != "" {
		fmt.Fprintf(result, "%sIn reply to: %s\n", indent, msg.QuotedMessageID)
	}

	// 4. view-once marker.
	if msg.IsViewOnce {
		fmt.Fprintf(result, "%s[View Once]\n", indent)
	}

	// 5. ephemeral marker with expiration seconds when available.
	if msg.IsEphemeral {
		if msg.EphemeralExpiration > 0 {
			fmt.Fprintf(result, "%s[Ephemeral: expires in %ds]\n", indent, msg.EphemeralExpiration)
		} else {
			fmt.Fprintf(result, "%s[Ephemeral]\n", indent)
		}
	}

	// 6. deletion marker.
	if msg.DeletedAt != nil {
		fmt.Fprintf(result, "%s[Deleted at %s]\n", indent, m.formatDateTime(*msg.DeletedAt))
	}
}

// handleGetChatMessages handles the get_chat_messages tool request.
func (m *MCPServer) handleGetChatMessages(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	// get required chat_jid
	chatJID, err := request.RequireString("chat_jid")
	if err != nil {
		return mcp.NewToolResultError("chat_jid parameter is required"), nil
	}

	// get optional limit
	limit := request.GetFloat("limit", 50.0)
	if limit > 200 {
		limit = 200
	}

	// get optional timestamp filters
	var beforeTime *time.Time
	var afterTime *time.Time

	beforeStr := request.GetString("before_timestamp", "")
	if beforeStr != "" {
		t, err := m.parseTimestamp(beforeStr)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("invalid before_timestamp: %v", err)), nil
		}
		beforeTime = &t
	}

	afterStr := request.GetString("after_timestamp", "")
	if afterStr != "" {
		t, err := m.parseTimestamp(afterStr)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("invalid after_timestamp: %v", err)), nil
		}
		afterTime = &t
	}

	// get optional sender filter
	senderJID := request.GetString("from", "")

	// query database
	var messages []messaging.MessageWithNames

	if beforeTime != nil || afterTime != nil || senderJID != "" {
		// use new filtered method
		messages, err = m.msgRepo.GetChatMessagesWithNamesFiltered(
			ctx,
			chatJID,
			int(limit),
			beforeTime,
			afterTime,
			senderJID,
		)
	} else {
		// backward compatibility: use offset if no timestamp filters
		offset := request.GetFloat("offset", 0.0)
		messages, err = m.msgRepo.GetChatMessagesWithNames(ctx, chatJID, int(limit), int(offset))
	}

	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to get messages: %v", err)), nil
	}

	// format response
	var result strings.Builder
	fmt.Fprintf(&result, "Retrieved %d messages from chat %s", len(messages), chatJID)

	if senderJID != "" {
		fmt.Fprintf(&result, " (filtered by sender: %s)", senderJID)
	}
	if beforeTime != nil {
		fmt.Fprintf(&result, " (before: %s)", m.formatDateTime(*beforeTime))
	}
	if afterTime != nil {
		fmt.Fprintf(&result, " (after: %s)", m.formatDateTime(*afterTime))
	}
	result.WriteString(":\n\n")

	for i := len(messages) - 1; i >= 0; i-- { // reverse to show oldest first
		msg := messages[i]
		sender := getSenderDisplayName(msg)

		direction := "←"
		if msg.IsFromMe {
			direction = "→"
			sender = "You"
		}

		fmt.Fprintf(&result, "[%s] %s %s: %s\n",
			m.formatTime(msg.Timestamp),
			direction,
			sender,
			msg.Text)

		// show media metadata if present
		if msg.MediaMetadata != nil {
			meta := msg.MediaMetadata
			fmt.Fprintf(&result, "   📎 %s (%s, %s)",
				meta.FileName, meta.MimeType, formatFileSize(meta.FileSize))

			// add dimensions if available
			if dims := formatDimensions(meta.Width, meta.Height); dims != "" {
				fmt.Fprintf(&result, ", %s", dims)
			}

			// add duration if available
			if dur := formatDuration(meta.Duration); dur != "" {
				fmt.Fprintf(&result, ", %s", dur)
			}

			// show download status
			switch meta.DownloadStatus {
			case "downloaded":
				result.WriteString(" [Downloaded]")
				fmt.Fprintf(&result, "\n   Resource: whatsapp://media/%s", msg.ID)
			case "pending":
				result.WriteString(" [Not downloaded]")
			case "failed":
				result.WriteString(" [Download failed]")
			case "expired":
				result.WriteString(" [Expired]")
			}
			result.WriteString("\n")
		}

		// Phase-5 enrichments — additive, indent matches media block above.
		m.appendMessageEnrichments(ctx, &result, msg, "   ")
	}

	return mcp.NewToolResultText(result.String()), nil
}

// handleSearchMessages handles the search_messages tool request.
func (m *MCPServer) handleSearchMessages(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	// get query (can be empty when using 'from' parameter)
	query := request.GetString("query", "")

	// get optional limit
	limit := request.GetFloat("limit", 50.0)
	if limit > 200 {
		limit = 200
	}

	// get optional sender filter
	senderJID := request.GetString("from", "")

	// validate: must have either query or from
	if query == "" && senderJID == "" {
		return mcp.NewToolResultError("must provide either 'query' (text to search) or 'from' (sender JID) or both"), nil
	}

	// detect pattern type
	useGlob := detectPatternType(query)

	// search database
	messages, err := m.msgRepo.SearchMessagesWithNamesFiltered(ctx, query, useGlob, senderJID, int(limit))
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("search failed: %v", err)), nil
	}

	// format response
	var result strings.Builder
	fmt.Fprintf(&result, "Found %d messages matching '%s'", len(messages), query)
	if senderJID != "" {
		fmt.Fprintf(&result, " from sender %s", senderJID)
	}
	if useGlob {
		result.WriteString(" (using pattern matching)")
	}
	result.WriteString(":\n\n")

	for i, msg := range messages {
		sender := getSenderDisplayName(msg)

		if msg.IsFromMe {
			sender = "You"
		}

		fmt.Fprintf(&result, "%d. [%s] %s in chat %s:\n",
			i+1,
			m.formatDateTime(msg.Timestamp),
			sender,
			msg.ChatJID)
		fmt.Fprintf(&result, "   %s\n", msg.Text)

		// show media metadata if present
		if msg.MediaMetadata != nil {
			meta := msg.MediaMetadata
			fmt.Fprintf(&result, "   📎 %s (%s, %s)",
				meta.FileName, meta.MimeType, formatFileSize(meta.FileSize))

			// add dimensions if available
			if dims := formatDimensions(meta.Width, meta.Height); dims != "" {
				fmt.Fprintf(&result, ", %s", dims)
			}

			// add duration if available
			if dur := formatDuration(meta.Duration); dur != "" {
				fmt.Fprintf(&result, ", %s", dur)
			}

			// show download status
			switch meta.DownloadStatus {
			case "downloaded":
				result.WriteString(" [Downloaded]")
				fmt.Fprintf(&result, "\n   Resource: whatsapp://media/%s", msg.ID)
			case "pending":
				result.WriteString(" [Not downloaded]")
			case "failed":
				result.WriteString(" [Download failed]")
			case "expired":
				result.WriteString(" [Expired]")
			}
			result.WriteString("\n")
		}

		// Phase-5 enrichments — additive, no-op when message has no new fields.
		m.appendMessageEnrichments(ctx, &result, msg, "   ")

		result.WriteString("\n")
	}

	return mcp.NewToolResultText(result.String()), nil
}

// handleFindChat handles the find_chat tool request.
func (m *MCPServer) handleFindChat(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	// get required search parameter
	search, err := request.RequireString("search")
	if err != nil {
		return mcp.NewToolResultError("search parameter is required"), nil
	}

	// detect pattern type
	useGlob := detectPatternType(search)

	// search chats in database
	chats, err := m.msgRepo.SearchChatsFiltered(ctx, search, useGlob, 100)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to search chats: %v", err)), nil
	}

	// format response
	var result strings.Builder
	fmt.Fprintf(&result, "Found %d matching chats", len(chats))
	if useGlob {
		result.WriteString(" (using pattern matching)")
	}
	result.WriteString(":\n\n")

	for i, chat := range chats {
		chatType := "DM"
		if chat.IsGroup {
			chatType = "Group"
		}

		displayName := getDisplayName(chat)
		fmt.Fprintf(&result, "%d. [%s] %s\n", i+1, chatType, displayName)
		fmt.Fprintf(&result, "   JID: %s\n", chat.JID)
		if chat.ContactName != "" && chat.PushName != "" && chat.ContactName != chat.PushName {
			fmt.Fprintf(&result, "   (Contact: %s, Push: %s)\n", chat.ContactName, chat.PushName)
		}
		result.WriteString("\n")
	}

	return mcp.NewToolResultText(result.String()), nil
}

// handleSendMessage handles the send_message tool request.
func (m *MCPServer) handleSendMessage(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	// get required parameters
	chatJID, err := request.RequireString("chat_jid")
	if err != nil {
		return mcp.NewToolResultError("chat_jid parameter is required"), nil
	}

	text, err := request.RequireString("text")
	if err != nil {
		return mcp.NewToolResultError("text parameter is required"), nil
	}

	// check WhatsApp connection
	if !m.wa.IsLoggedIn() {
		return mcp.NewToolResultError("WhatsApp is not connected"), nil
	}

	// send message
	err = m.wa.SendTextMessage(ctx, chatJID, text)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to send message: %v", err)), nil
	}

	return mcp.NewToolResultText(fmt.Sprintf("Message sent successfully to %s", chatJID)), nil
}

// handleLoadMoreMessages handles the load_more_messages tool request.
func (m *MCPServer) handleLoadMoreMessages(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	// get required chat_jid
	chatJID, err := request.RequireString("chat_jid")
	if err != nil {
		return mcp.NewToolResultError("chat_jid parameter is required"), nil
	}

	// get optional count (default 50, max 200)
	count := int(request.GetFloat("count", 50.0))
	if count > 200 {
		count = 200
	}
	if count < 1 {
		count = 1
	}

	// get optional wait_for_sync (default true)
	waitForSync := request.GetBool("wait_for_sync", true)

	// check WhatsApp connection
	if !m.wa.IsLoggedIn() {
		return mcp.NewToolResultError("WhatsApp is not connected"), nil
	}

	// request history sync
	messages, err := m.wa.RequestHistorySync(ctx, chatJID, count, waitForSync)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to load messages: %v", err)), nil
	}

	// format response
	var result strings.Builder

	if waitForSync {
		fmt.Fprintf(&result, "Loaded %d additional messages from chat %s:\n\n", len(messages), chatJID)

		// format messages (oldest first, like get_chat_messages)
		for i := len(messages) - 1; i >= 0; i-- {
			msg := messages[i]
			// Inline display-name logic: whatsapp.Client.RequestHistorySync still returns
			// storage.MessageWithNames until Plan 05 migrates whatsapp/. Field names are
			// identical to messaging.MessageWithNames per D-12; inlined here to avoid type mismatch.
			sender := msg.SenderContactName
			if sender == "" {
				sender = msg.SenderPushName
			}
			if sender == "" {
				sender = msg.SenderJID
			}

			direction := "←"
			if msg.IsFromMe {
				direction = "→"
				sender = "You"
			}

			fmt.Fprintf(&result, "[%s] %s %s: %s\n",
				m.formatTime(msg.Timestamp),
				direction,
				sender,
				msg.Text)

			// show media metadata if present
			if msg.MediaMetadata != nil {
				meta := msg.MediaMetadata
				fmt.Fprintf(&result, "   📎 %s (%s, %s)",
					meta.FileName, meta.MimeType, formatFileSize(meta.FileSize))

				// add dimensions if available
				if dims := formatDimensions(meta.Width, meta.Height); dims != "" {
					fmt.Fprintf(&result, ", %s", dims)
				}

				// add duration if available
				if dur := formatDuration(meta.Duration); dur != "" {
					fmt.Fprintf(&result, ", %s", dur)
				}

				// show download status
				switch meta.DownloadStatus {
				case "downloaded":
					result.WriteString(" [Downloaded]")
				case "pending":
					result.WriteString(" [Not downloaded]")
				case "failed":
					result.WriteString(" [Download failed]")
				case "expired":
					result.WriteString(" [Expired]")
				}
				result.WriteString("\n")
			}
		}
	} else {
		fmt.Fprintf(&result, "History sync request sent for chat %s (%d messages). Messages will load in the background. Use get_chat_messages to see them once loaded.", chatJID, count)
	}

	return mcp.NewToolResultText(result.String()), nil
}

// handleGetMyInfo handles the get_my_info tool request.
func (m *MCPServer) handleGetMyInfo(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	// check WhatsApp connection
	if !m.wa.IsLoggedIn() {
		return mcp.NewToolResultError("WhatsApp is not connected"), nil
	}

	// get user info
	myInfo, err := m.wa.GetMyInfo(ctx)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to get user info: %v", err)), nil
	}

	// format response
	var result strings.Builder
	fmt.Fprintf(&result, "Your WhatsApp Profile:\n\n")
	fmt.Fprintf(&result, "JID: %s\n", myInfo.JID)

	if myInfo.PushName != "" {
		fmt.Fprintf(&result, "Display Name: %s\n", myInfo.PushName)
	}

	if myInfo.Status != "" {
		fmt.Fprintf(&result, "Status/Bio: %s\n", myInfo.Status)
	} else {
		fmt.Fprintf(&result, "Status/Bio: (not set)\n")
	}

	if myInfo.BusinessName != "" {
		fmt.Fprintf(&result, "Business Name: %s\n", myInfo.BusinessName)
	}

	if myInfo.PictureURL != "" {
		fmt.Fprintf(&result, "\nProfile Picture:\n")
		fmt.Fprintf(&result, "  Picture ID: %s\n", myInfo.PictureID)
		fmt.Fprintf(&result, "  URL: %s\n", myInfo.PictureURL)
	} else {
		fmt.Fprintf(&result, "\nProfile Picture: (not set)\n")
	}

	return mcp.NewToolResultText(result.String()), nil
}

// handleGetReactionsForMessage handles the get_reactions_for_message tool request (MSG-03).
func (m *MCPServer) handleGetReactionsForMessage(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	messageID, err := request.RequireString("message_id")
	if err != nil {
		return mcp.NewToolResultError("message_id parameter is required"), nil
	}

	reactions, err := m.msgRepo.GetReactionsForMessage(ctx, messageID)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to get reactions: %v", err)), nil
	}

	if len(reactions) == 0 {
		return mcp.NewToolResultText("(no reactions)"), nil
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "Found %d reactions for message %s:\n\n", len(reactions), messageID)
	for _, r := range reactions {
		fmt.Fprintf(&sb, "%s from %s at %s\n", r.Emoji, r.SenderJID, m.formatDateTime(r.Timestamp))
	}
	return mcp.NewToolResultText(sb.String()), nil
}

// handleGetEditHistory handles the get_edit_history tool request (MSG-01).
func (m *MCPServer) handleGetEditHistory(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	messageID, err := request.RequireString("message_id")
	if err != nil {
		return mcp.NewToolResultError("message_id parameter is required"), nil
	}

	entries, err := m.msgRepo.GetEditHistory(ctx, messageID)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to get edit history: %v", err)), nil
	}

	if len(entries) == 0 {
		return mcp.NewToolResultText("(no edits)"), nil
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "Edit history for message %s (%d edits):\n\n", messageID, len(entries))
	for _, e := range entries {
		fmt.Fprintf(&sb, "[%s] %q -> %q\n", m.formatDateTime(e.EditedAt), e.OldContent, e.NewContent)
	}
	return mcp.NewToolResultText(sb.String()), nil
}

// handleGetPollVotes handles the get_poll_votes tool request (MSG-04).
func (m *MCPServer) handleGetPollVotes(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	messageID, err := request.RequireString("message_id")
	if err != nil {
		return mcp.NewToolResultError("message_id parameter is required"), nil
	}

	options, err := m.msgRepo.GetPollOptions(ctx, messageID)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to get poll options: %v", err)), nil
	}
	votes, err := m.msgRepo.GetPollVotes(ctx, messageID)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to get poll votes: %v", err)), nil
	}

	if len(votes) == 0 {
		return mcp.NewToolResultText("(no votes)"), nil
	}

	// Map 0-based option index → option name so votes render human-readably.
	byIdx := make(map[int]string, len(options))
	for _, o := range options {
		byIdx[o.OptionIndex] = o.OptionName
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "Poll votes for message %s (%d voters):\n\n", messageID, len(votes))
	for _, v := range votes {
		names := make([]string, 0, len(v.SelectedIndices))
		for _, idx := range v.SelectedIndices {
			if name, ok := byIdx[idx]; ok {
				names = append(names, name)
			} else {
				names = append(names, fmt.Sprintf("#%d", idx))
			}
		}
		if len(names) == 0 {
			fmt.Fprintf(&sb, "%s voted: (cleared vote) at %s\n", v.VoterJID, m.formatDateTime(v.VotedAt))
		} else {
			fmt.Fprintf(&sb, "%s voted: %s at %s\n", v.VoterJID, strings.Join(names, ", "), m.formatDateTime(v.VotedAt))
		}
	}
	return mcp.NewToolResultText(sb.String()), nil
}

// handleGetCallLog handles the get_call_log tool request (EVENT-05).
func (m *MCPServer) handleGetCallLog(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	chatJID, err := request.RequireString("chat_jid")
	if err != nil {
		return mcp.NewToolResultError("chat_jid parameter is required"), nil
	}

	limit := int(request.GetFloat("limit", 50.0))
	if limit > 200 {
		limit = 200
	}
	if limit < 1 {
		limit = 1
	}

	entries, err := m.msgRepo.ListCallLog(ctx, chatJID, limit)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to get call log: %v", err)), nil
	}

	if len(entries) == 0 {
		return mcp.NewToolResultText("(no calls)"), nil
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "Call log for %s (%d events):\n\n", chatJID, len(entries))
	for _, e := range entries {
		fmt.Fprintf(&sb, "[%s] %s from %s", m.formatDateTime(e.Timestamp), e.EventType, e.CallerJID)
		if e.Reason != "" {
			fmt.Fprintf(&sb, " — %s", e.Reason)
		}
		sb.WriteString("\n")
	}
	return mcp.NewToolResultText(sb.String()), nil
}

// handleGetChatReceipts handles the get_chat_receipts tool request (EVENT-01).
func (m *MCPServer) handleGetChatReceipts(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	messageID, err := request.RequireString("message_id")
	if err != nil {
		return mcp.NewToolResultError("message_id parameter is required"), nil
	}

	receipts, err := m.msgRepo.GetReceiptsForMessage(ctx, messageID)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to get receipts: %v", err)), nil
	}

	if len(receipts) == 0 {
		return mcp.NewToolResultText("(no receipts)"), nil
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "Receipts for message %s (%d):\n\n", messageID, len(receipts))
	for _, r := range receipts {
		fmt.Fprintf(&sb, "%s %s at %s\n", r.RecipientJID, r.ReceiptType, m.formatDateTime(r.ReceivedAt))
	}
	return mcp.NewToolResultText(sb.String()), nil
}

// connectionStatePayload is the JSON body returned by get_connection_state.
// ban_expires is emitted only when the last observed kind was "temp_banned"
// (non-zero Expires); ban_code is emitted when non-zero for the same reason.
// Using pointer fields + omitempty keeps the payload tight for non-ban states.
type connectionStatePayload struct {
	Kind        string `json:"kind"`
	BanCode     *int   `json:"ban_code,omitempty"`
	BanExpires  string `json:"ban_expires,omitempty"`
}

// handleGetConnectionState handles the get_connection_state tool request
// (EVENT-10). It returns the most recent Kind / banCode / banExpires observed
// by Client.handleConnection — letting MCP clients that cannot subscribe to
// webhooks still detect a temp_banned / disconnected degraded state.
func (m *MCPServer) handleGetConnectionState(_ context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if m.wa == nil {
		return mcp.NewToolResultError("WhatsApp client not initialized"), nil
	}

	kind, banCode, banExpires := m.wa.ConnectionState()

	payload := connectionStatePayload{Kind: kind}
	if banCode != 0 {
		code := banCode
		payload.BanCode = &code
	}
	if !banExpires.IsZero() {
		payload.BanExpires = m.formatDateTime(banExpires)
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to marshal connection state: %v", err)), nil
	}
	return mcp.NewToolResultText(string(body)), nil
}
