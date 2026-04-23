package mcp

import (
	"github.com/mark3labs/mcp-go/mcp"
)

// registerTools defines all MCP tools available to clients.
func (m *MCPServer) registerTools() {
	// 1. list all chats
	m.server.AddTool(
		mcp.NewTool("list_chats",
			mcp.WithDescription("List WhatsApp conversations ordered by most recent activity. Returns chat details including JID, name, last message timestamp, and unread count."),
			mcp.WithNumber("limit",
				mcp.Description("maximum number of chats to return (default: 50, max: 100)"),
			),
		),
		m.handleListChats,
	)

	// 2. get messages from specific chat
	m.server.AddTool(
		mcp.NewTool("get_chat_messages",
			mcp.WithDescription("Retrieve message history from a specific WhatsApp chat. Supports pagination via timestamps or offset, and can filter by sender."),
			mcp.WithString("chat_jid",
				mcp.Required(),
				mcp.Description("chat JID (WhatsApp identifier) from find_chat or list_chats"),
			),
			mcp.WithNumber("limit",
				mcp.Description("maximum number of messages to return (default: 50, max: 200)"),
			),
			mcp.WithString("before_timestamp",
				mcp.Description("get messages before this timestamp (ISO 8601 format)"),
			),
			mcp.WithString("after_timestamp",
				mcp.Description("get messages after this timestamp (ISO 8601 format)"),
			),
			mcp.WithString("from",
				mcp.Description("filter messages by sender JID (e.g., for filtering one person's messages in a group chat)"),
			),
			mcp.WithNumber("offset",
				mcp.Description("number of messages to skip for pagination (default: 0)"),
			),
		),
		m.handleGetChatMessages,
	)

	// 3. search messages by text
	m.server.AddTool(
		mcp.NewTool("search_messages",
			mcp.WithDescription("Search for messages across all WhatsApp chats by text content or sender. Supports pattern matching with wildcards (*, ?, [abc])."),
			mcp.WithString("query",
				mcp.Description("text pattern to search for (optional: can be omitted when using only 'from' parameter)"),
			),
			mcp.WithString("from",
				mcp.Description("filter by sender JID to find all messages from a specific person across all chats"),
			),
			mcp.WithNumber("limit",
				mcp.Description("maximum number of results to return (default: 50, max: 200)"),
			),
		),
		m.handleSearchMessages,
	)

	// 4. find chat by name or JID
	m.server.AddTool(
		mcp.NewTool("find_chat",
			mcp.WithDescription("Find WhatsApp chats by searching names or JIDs. Supports pattern matching with wildcards. Returns matching chats with their JIDs."),
			mcp.WithString("search",
				mcp.Required(),
				mcp.Description("search pattern (supports wildcards: *, ?, [abc])"),
			),
		),
		m.handleFindChat,
	)

	// 5. send message
	m.server.AddTool(
		mcp.NewTool("send_message",
			mcp.WithDescription("Send a text message to a WhatsApp chat (DM or group)."),
			mcp.WithString("chat_jid",
				mcp.Required(),
				mcp.Description("recipient chat JID from find_chat or list_chats"),
			),
			mcp.WithString("text",
				mcp.Required(),
				mcp.Description("message text to send"),
			),
		),
		m.handleSendMessage,
	)

	// 6. load more messages on-demand
	m.server.AddTool(
		mcp.NewTool("load_more_messages",
			mcp.WithDescription("Fetch additional message history from WhatsApp servers for a specific chat. Use when you need older messages not yet in the database."),
			mcp.WithString("chat_jid",
				mcp.Required(),
				mcp.Description("chat JID to fetch history for"),
			),
			mcp.WithNumber("count",
				mcp.Description("number of messages to fetch (default: 50, max: 200)"),
			),
			mcp.WithBoolean("wait_for_sync",
				mcp.Description("if true (default), waits for messages to arrive before returning. If false, messages load in background."),
			),
		),
		m.handleLoadMoreMessages,
	)

	// 7. get my info
	m.server.AddTool(
		mcp.NewTool("get_my_info",
			mcp.WithDescription("Get your own WhatsApp profile information including JID, display name, status/bio, and profile picture URL."),
		),
		m.handleGetMyInfo,
	)

	// 8. get reactions for message (MSG-03)
	m.server.AddTool(
		mcp.NewTool("get_reactions_for_message",
			mcp.WithDescription("Retrieve all reactions (emoji + sender JID) for a specific WhatsApp message."),
			mcp.WithString("message_id",
				mcp.Required(),
				mcp.Description("message id returned by get_chat_messages or search_messages"),
			),
		),
		m.handleGetReactionsForMessage,
	)

	// 9. get edit history (MSG-01)
	m.server.AddTool(
		mcp.NewTool("get_edit_history",
			mcp.WithDescription("Retrieve the full edit timeline (old/new content per edit) for a message that has been edited."),
			mcp.WithString("message_id",
				mcp.Required(),
				mcp.Description("message id"),
			),
		),
		m.handleGetEditHistory,
	)

	// 10. get poll votes (MSG-04)
	m.server.AddTool(
		mcp.NewTool("get_poll_votes",
			mcp.WithDescription("Retrieve per-voter vote breakdown for a poll creation message. Resolves encrypted option indices to option names."),
			mcp.WithString("message_id",
				mcp.Required(),
				mcp.Description("poll creation message id"),
			),
		),
		m.handleGetPollVotes,
	)

	// 11. get call log (EVENT-05)
	m.server.AddTool(
		mcp.NewTool("get_call_log",
			mcp.WithDescription("Retrieve the call log for a WhatsApp chat — returns call events with caller, timestamp, type, reason."),
			mcp.WithString("chat_jid",
				mcp.Required(),
				mcp.Description("chat JID from find_chat"),
			),
			mcp.WithNumber("limit",
				mcp.Description("max events to return (default 50, max 200)"),
			),
		),
		m.handleGetCallLog,
	)

	// 12. get chat receipts (EVENT-01)
	m.server.AddTool(
		mcp.NewTool("get_chat_receipts",
			mcp.WithDescription("Retrieve delivery/read/played receipts for a specific message."),
			mcp.WithString("message_id",
				mcp.Required(),
				mcp.Description("message id"),
			),
		),
		m.handleGetChatReceipts,
	)

	// 13. get connection state (EVENT-10)
	m.server.AddTool(
		mcp.NewTool("get_connection_state",
			mcp.WithDescription("Report the most recent WhatsApp connection-lifecycle state observed by the client (EVENT-04 / EVENT-10). Useful for MCP clients that cannot subscribe to webhooks but still need to detect degraded connectivity or temporary bans. Returns JSON with kind, ban_code, and ban_expires (omitted when unset)."),
		),
		m.handleGetConnectionState,
	)
}
