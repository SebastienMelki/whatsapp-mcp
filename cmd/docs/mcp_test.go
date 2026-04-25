package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGenerateMCPReference_IsDeterministic(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "mcp-reference.mdx")
	// goldenDir intentionally points at a nonexistent directory — the example
	// section is simply omitted, exercising the no-golden code path.
	require.NoError(t, generateMCPReference(out, filepath.Join(dir, "nonexistent")))
	first, err := os.ReadFile(out)
	require.NoError(t, err)
	require.NoError(t, generateMCPReference(out, filepath.Join(dir, "nonexistent")))
	second, err := os.ReadFile(out)
	require.NoError(t, err)
	require.Equal(t, string(first), string(second), "generator must be deterministic")
}

func TestGenerateMCPReference_ContainsEveryTool(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "mcp-reference.mdx")
	require.NoError(t, generateMCPReference(out, ""))
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	content := string(data)
	for _, name := range []string{"list_chats", "find_chat", "get_chat_messages", "send_message", "get_connection_state"} {
		require.True(t, strings.Contains(content, "## `"+name+"`"),
			"tool %s missing from generated MDX", name)
	}
}

func TestGenerateMCPReference_FrontmatterAndPreamble(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "mcp-reference.mdx")
	require.NoError(t, generateMCPReference(out, ""))
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	content := string(data)
	require.True(t, strings.HasPrefix(content, "---\n"), "expected MDX frontmatter delimiter")
	require.Contains(t, content, `title: "MCP API Reference"`)
	require.Contains(t, content, "go run ./cmd/docs mcp")
}
