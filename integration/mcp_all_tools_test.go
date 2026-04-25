//go:build integration

package integration

// TestMCPAllTools invokes every MCP tool registered in mcp/tools.go against
// the in-process MCPServer and asserts a normalized JSON golden per tool.
//
// Coverage audit: the coverage_audit subtest enumerates all registered tool
// names via rig.MCP.ListToolNames() and fails loudly if any tool lacks a row
// in the cases table. This enforces the invariant that adding a new tool to
// mcp/tools.go without a corresponding golden is a CI failure.
//
// Goldens: integration/testdata/mcp/<tool_name>.json. Regenerate via:
//
//	go test -tags integration -update -run TestMCPAllTools ./integration/...
//
// These goldens become DOCS-03 per-tool request/response examples (plan 06-08).

import (
	"context"
	"path/filepath"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMCPAllTools(t *testing.T) {
	rig := RequireWhatsApp(t)
	require.NoError(t, rig.Start())
	ctx := context.Background()

	// cases covers every tool registered in mcp/tools.go as of Phase 5.
	// Tool names must exactly match the name strings in mcp/tools.go AddTool calls.
	// Arguments use zero-value / fixture placeholders so the tool returns a valid
	// (possibly empty) result — the golden captures the empty-state shape.
	cases := []struct {
		tool string
		args map[string]any
	}{
		// Core messaging tools
		{"list_chats", map[string]any{}},
		{"get_chat_messages", map[string]any{"chat_jid": rig.Fixtures.SecondJID}},
		{"search_messages", map[string]any{"query": "golden seed"}},
		{"find_chat", map[string]any{"search": "WAMCP"}},
		{"send_message", map[string]any{"chat_jid": rig.Fixtures.SecondJID, "text": "mcp integration test"}},
		{"load_more_messages", map[string]any{"chat_jid": rig.Fixtures.SecondJID, "count": float64(5), "wait_for_sync": false}},
		{"get_my_info", map[string]any{}},
		// Phase-5 enrichment tools
		{"get_reactions_for_message", map[string]any{"message_id": rig.Fixtures.SeedMessageID}},
		{"get_edit_history", map[string]any{"message_id": rig.Fixtures.SeedMessageID}},
		{"get_poll_votes", map[string]any{"message_id": rig.Fixtures.SeedMessageID}},
		{"get_call_log", map[string]any{"chat_jid": rig.Fixtures.SecondJID, "limit": float64(5)}},
		{"get_chat_receipts", map[string]any{"message_id": rig.Fixtures.SeedMessageID}},
		// Connection state tool
		{"get_connection_state", map[string]any{}},
	}

	covered := map[string]bool{}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.tool, func(t *testing.T) {
			got := rig.MCP.Call(ctx, t, tc.tool, tc.args)
			AssertGolden(t, filepath.Join("testdata", "mcp", tc.tool+".json"), got, rig.Fixtures)
			covered[tc.tool] = true
		})
	}

	// coverage_audit ensures no registered tool is silently missing a golden.
	// Adding a new tool to mcp/tools.go without updating this file causes a
	// clear failure: "MCP tools registered but not covered by TestMCPAllTools".
	t.Run("coverage_audit", func(t *testing.T) {
		registered := rig.MCP.ListToolNames()
		sort.Strings(registered)
		var missing []string
		for _, name := range registered {
			if !covered[name] {
				missing = append(missing, name)
			}
		}
		require.Empty(t, missing,
			"MCP tools registered but not covered by TestMCPAllTools: %v — add a row and a golden.", missing)
	})
}
