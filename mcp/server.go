package mcp

import (
	"log"
	"sort"
	"time"

	"whatsapp-mcp/storage/messaging"
	"whatsapp-mcp/whatsapp"

	"github.com/mark3labs/mcp-go/mcp"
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
	sort.Strings(names)
	return names
}

// RegisteredToolSchemas returns the full mcp.Tool descriptors (name,
// description, InputSchema) for every tool registered on the server, sorted
// alphabetically by tool name. Used by cmd/docs/ (DOCS-03) to produce the
// per-tool MDX sections from the same registry the server actually dispatches.
func (m *MCPServer) RegisteredToolSchemas() []mcp.Tool {
	toolMap := m.server.ListTools()
	names := make([]string, 0, len(toolMap))
	for name := range toolMap {
		names = append(names, name)
	}
	sort.Strings(names)
	schemas := make([]mcp.Tool, 0, len(names))
	for _, name := range names {
		schemas = append(schemas, toolMap[name].Tool)
	}
	return schemas
}

// NewForDocs returns an MCPServer whose tools/prompts/resources are
// registered but whose WhatsApp client and repository are nil. Exclusively
// used by cmd/docs/ to walk the tool registry for DOCS-03 generation;
// handlers must never be invoked on a server constructed via NewForDocs().
func NewForDocs() *MCPServer {
	s := server.NewMCPServer(
		"WhatsApp MCP",
		"1.0.0",
		server.WithToolCapabilities(true),
		server.WithPromptCapabilities(true),
		server.WithResourceCapabilities(true, true),
	)
	m := &MCPServer{
		server:   s,
		log:      log.Default(),
		timezone: time.UTC,
	}
	m.registerTools()
	m.registerPrompts()
	m.registerResources()
	return m
}
