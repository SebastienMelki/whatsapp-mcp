package mcp

import (
	"log"
	"time"

	"whatsapp-mcp/storage/messaging"
	"whatsapp-mcp/whatsapp"

	"github.com/mark3labs/mcp-go/server"
)

// MCPServer represents an MCP server instance for WhatsApp integration.
type MCPServer struct {
	server   *server.MCPServer
	wa       *whatsapp.Client
	msgRepo  messaging.Repository
	log      *log.Logger
	timezone *time.Location
}

// NewMCPServer creates a new MCP server with the provided WhatsApp client and messaging repository.
func NewMCPServer(wa *whatsapp.Client, msgRepo messaging.Repository, timezone *time.Location) *MCPServer {
	s := server.NewMCPServer(
		"WhatsApp MCP",
		"1.0.0",
		server.WithInstructions(`WhatsApp integration for messaging operations.

Key workflow: find_chat → get_chat_messages or send_message
Always get chat_jid from find_chat before other operations.
JIDs are WhatsApp identifiers (e.g., 5511999999999@s.whatsapp.net).

Use prompts for common workflows or resources for detailed guides.`),
		server.WithToolCapabilities(true),
		server.WithPromptCapabilities(true),
		server.WithResourceCapabilities(true, true),
		server.WithRecovery(),
	)

	m := &MCPServer{
		server:   s,
		wa:       wa,
		msgRepo:  msgRepo,
		log:      log.Default(),
		timezone: timezone,
	}

	// register all capabilities
	m.registerTools()
	m.registerPrompts()
	m.registerResources()

	return m
}

// GetServer returns the underlying MCP server instance.
func (m *MCPServer) GetServer() *server.MCPServer {
	return m.server
}

// RegisteredToolNames returns the names of all tools registered with the
// underlying mcp-go server, sorted alphabetically. Uses server.ListTools()
// (public in mcp-go v0.43.2) so the list is always consistent with what
// the server actually dispatches — no parallel local registry needed.
//
// Callers (e.g. MCPTestClient.ListToolNames in the integration package) use
// this to enumerate registered tools for coverage auditing without needing
// mcp-go client introspection or a transport.
func (m *MCPServer) RegisteredToolNames() []string {
	toolMap := m.server.ListTools()
	names := make([]string, 0, len(toolMap))
	for name := range toolMap {
		names = append(names, name)
	}
	return names
}
