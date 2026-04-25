//go:build integration

package integration

// MCPTestClient invokes tools on an in-process MCPServer assembled from the
// real production wiring — no transport, no subprocess.
//
// Call design: because the mcp-go v0.43.2 server stores each registered tool
// alongside its handler in server.ServerTool.Handler (a public field), we
// dispatch through that directly via GetServer().ListTools()[name].Handler.
// This is the same dispatch path the mcp-go SSE/stdio transports use
// internally, so we exercise the exact same production handler without needing
// an HTTP or stdio round-trip.
//
// Response encoding: handlers return *mcp.CallToolResult with a text content
// slice. Call wraps the first text content in a JSON envelope:
//
//	{"tool": "<name>", "content": "<handler text output>", "is_error": false}
//
// This envelope is stable across all tools and feeds AssertGolden / Normalize
// in the integration golden harness. The plain-text handler output is stored
// as the "content" string value so the normalizer's regex rules still apply
// to any JIDs or timestamps the handler embeds.

import (
	"context"
	"encoding/json"
	"sort"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"

	mcpserver "whatsapp-mcp/mcp"
)

// MCPTestClient wraps an in-process MCPServer and exposes Call / ListToolNames
// for use by TestMCPAllTools and the coverage audit. The empty-struct placeholder
// previously declared in helpers.go is replaced by this definition when the
// integration build tag is active.
//
// Construct via NewMCPTestClient; the TestRig field MCP is populated by
// TestRig.Start after all production components are wired.
type MCPTestClient struct {
	server *mcpserver.MCPServer
}

// NewMCPTestClient returns an MCPTestClient backed by the given production
// MCPServer. The server must already have been constructed via
// mcpserver.NewMCPServer so that all tools are registered before the first
// Call.
func NewMCPTestClient(srv *mcpserver.MCPServer) *MCPTestClient {
	return &MCPTestClient{server: srv}
}

// mcpCallEnvelope is the JSON shape returned by Call. Keeping it stable across
// all tools means the golden files have a uniform top-level structure that docs
// generators (plan 06-08) can parse predictably.
type mcpCallEnvelope struct {
	Tool    string `json:"tool"`
	Content string `json:"content"`
	IsError bool   `json:"is_error"`
}

// Call invokes the named tool with the given argument map and returns a
// JSON-encoded envelope (mcpCallEnvelope) suitable for golden assertion.
//
// Dispatch path: GetServer().ListTools()[toolName].Handler — identical to the
// mcp-go transport dispatch, so handler logic is exercised unchanged.
//
// The test is failed immediately (t.Fatal) if:
//   - the tool name is not registered
//   - marshaling the result envelope fails
//
// Handler errors that the handler itself returns as *mcp.CallToolResult with
// IsError=true are recorded faithfully in the envelope so goldens capture
// error shapes too.
func (c *MCPTestClient) Call(ctx context.Context, t *testing.T, toolName string, args map[string]any) []byte {
	t.Helper()

	tools := c.server.GetServer().ListTools()
	st, ok := tools[toolName]
	if !ok {
		names := make([]string, 0, len(tools))
		for name := range tools {
			names = append(names, name)
		}
		sort.Strings(names)
		t.Fatalf("MCPTestClient.Call: tool %q not registered (registered: %v)", toolName, names)
		return nil
	}

	req := mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Name:      toolName,
			Arguments: args,
		},
	}

	result, err := st.Handler(ctx, req)
	if err != nil {
		t.Fatalf("MCPTestClient.Call: tool %q returned error: %v", toolName, err)
		return nil
	}

	env := mcpCallEnvelope{
		Tool:    toolName,
		IsError: result != nil && result.IsError,
	}
	if result != nil && len(result.Content) > 0 {
		if tc, ok2 := result.Content[0].(mcp.TextContent); ok2 {
			env.Content = tc.Text
		}
	}

	out, marshalErr := json.MarshalIndent(env, "", "  ")
	if marshalErr != nil {
		t.Fatalf("MCPTestClient.Call: marshal envelope for tool %q: %v", toolName, marshalErr)
		return nil
	}
	return out
}

// ListToolNames returns the names of all tools registered with the underlying
// MCPServer, sorted alphabetically. Delegates to
// (*mcpserver.MCPServer).RegisteredToolNames() which reads from the mcp-go
// server.ListTools() map — no parallel registry maintained here.
func (c *MCPTestClient) ListToolNames() []string {
	names := c.server.RegisteredToolNames()
	out := make([]string, len(names))
	copy(out, names)
	sort.Strings(out)
	return out
}
