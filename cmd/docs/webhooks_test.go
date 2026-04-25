package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"whatsapp-mcp/webhook"

	"github.com/stretchr/testify/require"
)

// TestGenerateWebhookReference_IsDeterministic asserts that two consecutive
// generator runs against unchanged source produce byte-identical output.
func TestGenerateWebhookReference_IsDeterministic(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "webhooks-reference.mdx")
	require.NoError(t, generateWebhookReference(out, "../../webhook", "../../integration/testdata/webhooks"))
	first, err := os.ReadFile(out)
	require.NoError(t, err)
	require.NoError(t, generateWebhookReference(out, "../../webhook", "../../integration/testdata/webhooks"))
	second, err := os.ReadFile(out)
	require.NoError(t, err)
	require.Equal(t, string(first), string(second), "generator must be deterministic")
}

// TestGenerateWebhookReference_CoversEveryEventType asserts that the generated
// MDX contains an H2 header for a representative sample of event values.
func TestGenerateWebhookReference_CoversEveryEventType(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "webhooks-reference.mdx")
	require.NoError(t, generateWebhookReference(out, "../../webhook", "../../integration/testdata/webhooks"))
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	content := string(data)
	for _, v := range []string{
		"message.received",
		"message.edited",
		"receipt.delivered",
		"group.member_added",
		"call.offer",
		"connection.connected",
		"connection.temp_banned",
		"poll.voted",
	} {
		require.True(t, strings.Contains(content, "## `"+v+"`"),
			"event %s missing from generated MDX", v)
	}
}

// TestGenerateWebhookReference_FrontmatterAndPreamble asserts the MDX file
// begins with frontmatter and contains a "do not edit" preamble.
func TestGenerateWebhookReference_FrontmatterAndPreamble(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "webhooks-reference.mdx")
	require.NoError(t, generateWebhookReference(out, "../../webhook", "../../integration/testdata/webhooks"))
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	content := string(data)
	require.True(t, strings.HasPrefix(content, "---\n"), "expected MDX frontmatter delimiter")
	require.Contains(t, content, `title: "Webhook API Reference"`)
	require.Contains(t, content, "go run ./cmd/docs webhooks")
}

// TestGenerateWebhookReference_EmbedsGoldenExample asserts that when a golden
// JSON exists for an event scenario, it is embedded as a fenced ```json block
// under an "### Example" header.
func TestGenerateWebhookReference_EmbedsGoldenExample(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "webhooks-reference.mdx")
	require.NoError(t, generateWebhookReference(out, "../../webhook", "../../integration/testdata/webhooks"))
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	content := string(data)
	// message.received has a golden — assert its example header + a fragment of
	// the golden's content + the fenced json block.
	require.Contains(t, content, "### Example")
	require.Contains(t, content, "```json")
	require.Contains(t, content, `"event_type": "message.received"`)
}

// TestResolvePayloadName_CoversAllEventTypes is the drift gate: every
// EventType constant in webhook.AllEventTypes must have an entry in
// eventToPayloadStruct. If this fails, add the missing entry.
func TestResolvePayloadName_CoversAllEventTypes(t *testing.T) {
	require.Equalf(t, len(webhook.AllEventTypes), len(eventToPayloadStruct),
		"eventToPayloadStruct has %d entries but webhook.AllEventTypes has %d — drift detected",
		len(eventToPayloadStruct), len(webhook.AllEventTypes))
}
