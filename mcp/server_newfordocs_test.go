package mcp

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewForDocs_RegistersTools(t *testing.T) {
	srv := NewForDocs()
	require.NotNil(t, srv)
	require.NotNil(t, srv.GetServer())
	names := srv.RegisteredToolNames()
	require.NotEmpty(t, names, "NewForDocs must register the full tool set")
	require.True(t, slices.Contains(names, "list_chats"),
		"expected list_chats in tool registry; got: %v", names)
	schemas := srv.RegisteredToolSchemas()
	require.Equal(t, len(names), len(schemas), "names and schemas must be parallel slices")
}
