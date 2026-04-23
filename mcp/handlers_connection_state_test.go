package mcp

// Tests for the get_connection_state MCP tool (EVENT-10). The handler is
// exercised against a real *whatsapp.Client wired to a MockWhatsAppClient:
// we drive a ConnectionEvent through the domain dispatcher (which updates
// lastConnectionState under the Client's mutex) and then assert the JSON
// payload the tool returns.

import (
	"encoding/json"
	"testing"
	"time"

	"whatsapp-mcp/storage/messaging"
	"whatsapp-mcp/storage/storetest"
	"whatsapp-mcp/whatsapp"
	"whatsapp-mcp/whatsapp/whatsapptest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newConnectionStateBench wires a real whatsapp.Client against the in-memory
// messaging repo and returns the MCP server plus the mock adapter so tests
// can Emit ConnectionEvent values.
func newConnectionStateBench(t *testing.T) (*MCPServer, *whatsapptest.MockWhatsAppClient) {
	t.Helper()
	db := storetest.NewTestDB(t)
	repo := messaging.NewRepository(db)

	mock := &whatsapptest.MockWhatsAppClient{}
	// No WebhookManager — handleConnection's webhook emission guards on nil.
	client, err := whatsapp.NewClient(mock, repo, nil, whatsapp.MediaConfig{}, testLoggerCS(t))
	require.NoError(t, err, "construct whatsapp.Client")
	t.Cleanup(client.Disconnect)

	srv := NewMCPServer(client, repo, time.UTC)
	return srv, mock
}

// testLoggerCS wraps t.Log for the domain whatsapp.Logger interface.
type testLoggerCS_impl struct{ t *testing.T }

func (l testLoggerCS_impl) Errorf(f string, a ...any) { l.t.Logf("ERROR: "+f, a...) }
func (l testLoggerCS_impl) Warnf(f string, a ...any)  { l.t.Logf("WARN: "+f, a...) }
func (l testLoggerCS_impl) Infof(f string, a ...any)  { l.t.Logf("INFO: "+f, a...) }
func (l testLoggerCS_impl) Debugf(f string, a ...any) { l.t.Logf("DEBUG: "+f, a...) }

func testLoggerCS(t *testing.T) whatsapp.Logger { return testLoggerCS_impl{t: t} }

// TestGetConnectionState_InitialEmpty verifies the tool returns a valid
// JSON object with empty kind before any ConnectionEvent has been seen.
func TestGetConnectionState_InitialEmpty(t *testing.T) {
	srv, _ := newConnectionStateBench(t)

	out := textOf(srv.handleGetConnectionState(t.Context(), makeRequest("get_connection_state", nil)))

	var body map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &body))
	assert.Equal(t, "", body["kind"])
	_, hasBanCode := body["ban_code"]
	_, hasBanExpires := body["ban_expires"]
	assert.False(t, hasBanCode, "ban_code omitted when unset")
	assert.False(t, hasBanExpires, "ban_expires omitted when unset")
}

// TestGetConnectionState_Connected verifies a vanilla connected state
// returns kind="connected" with no ban fields.
func TestGetConnectionState_Connected(t *testing.T) {
	srv, mock := newConnectionStateBench(t)
	mock.Emit(whatsapptest.NewConnectionEvent("connected", "", "me@s.whatsapp.net", time.Now().UTC()))

	out := textOf(srv.handleGetConnectionState(t.Context(), makeRequest("get_connection_state", nil)))

	var body map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &body))
	assert.Equal(t, "connected", body["kind"])
	_, hasBanCode := body["ban_code"]
	_, hasBanExpires := body["ban_expires"]
	assert.False(t, hasBanCode)
	assert.False(t, hasBanExpires)
}

// TestGetConnectionState_TempBanned_EmitsBanCodeAndExpires verifies that
// a temp_banned ConnectionEvent surfaces banCode + banExpires through the
// tool's JSON output — the EVENT-10 primary use case.
func TestGetConnectionState_TempBanned_EmitsBanCodeAndExpires(t *testing.T) {
	srv, mock := newConnectionStateBench(t)

	expires := time.Unix(1_800_000_000, 0).UTC()
	evt := whatsapptest.NewConnectionEvent("temp_banned", "spam", "me@s.whatsapp.net", time.Now().UTC())
	evt.BanCode = 4
	evt.BanExpires = expires
	mock.Emit(evt)

	out := textOf(srv.handleGetConnectionState(t.Context(), makeRequest("get_connection_state", nil)))

	var body map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &body))
	assert.Equal(t, "temp_banned", body["kind"])
	assert.EqualValues(t, 4, body["ban_code"])
	assert.NotEmpty(t, body["ban_expires"], "ban_expires must be set on temp_banned")
}

// TestGetConnectionState_NilWhatsAppClient verifies the handler returns an
// error result (not a panic) when the MCPServer was constructed without a
// WhatsApp client — defensive behaviour for harnesses that mock-out wa.
func TestGetConnectionState_NilWhatsAppClient(t *testing.T) {
	srv, _, _ := newTestBench(t) // wa == nil per handlers_test.go harness

	result, err := srv.handleGetConnectionState(t.Context(), makeRequest("get_connection_state", nil))
	require.NoError(t, err)
	require.NotNil(t, result)
	assert.True(t, result.IsError, "expected IsError=true when wa is nil")
}
