package config

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// clearAllConfigEnv unsets every env var Load() reads so subtests start from a
// known blank slate regardless of the host shell's environment.
func clearAllConfigEnv(t *testing.T) {
	t.Helper()
	keys := []string{
		"WAMCP_LOG_FORMAT",
		"WAMCP_LOG_LEVEL",
		"WEBHOOK_URL",
		"WEBHOOK_MAX_RETRIES",
		"WEBHOOK_TIMEOUT_SECONDS",
		"WEBHOOK_WORKER_POOL_SIZE",
		"WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS",
		"DB_PATH",
		"WHATSAPP_DB_PATH",
		"WHATSAPP_HISTORY_DOWNLOAD_WORKERS",
		"TIMEZONE",
		"MCP_API_KEY",
		"MCP_PORT",
	}
	for _, k := range keys {
		t.Setenv(k, "")
	}
}

// TestLoad_DefaultsWhenUnset: with all env vars cleared, Load returns a valid
// Config populated with the documented defaults.
func TestLoad_DefaultsWhenUnset(t *testing.T) {
	clearAllConfigEnv(t)

	cfg, err := Load()
	require.NoError(t, err)
	require.NotNil(t, cfg)

	assert.Equal(t, "text", cfg.Log.Format)
	assert.Equal(t, "info", cfg.Log.Level)
	assert.Equal(t, 3, cfg.Webhook.MaxRetries)
	assert.Equal(t, 10*time.Second, cfg.Webhook.DeliveryTimeout)
	assert.Equal(t, 3, cfg.Webhook.WorkerPoolSize)
	assert.Equal(t, 100, cfg.Webhook.ChannelBufferSize)
	assert.Equal(t, false, cfg.Webhook.AllowPrivateTargets)
	assert.Equal(t, []time.Duration{0, 5 * time.Second, 15 * time.Second}, cfg.Webhook.RetryBackoff)
	assert.Equal(t, "UTC", cfg.WhatsApp.Timezone)
	assert.Equal(t, "8080", cfg.MCP.Port)
}

// TestLoad_ReadsEnv: env vars override defaults.
func TestLoad_ReadsEnv(t *testing.T) {
	clearAllConfigEnv(t)
	t.Setenv("WAMCP_LOG_LEVEL", "debug")
	t.Setenv("WEBHOOK_WORKER_POOL_SIZE", "8")
	t.Setenv("WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS", "true")

	cfg, err := Load()
	require.NoError(t, err)

	assert.Equal(t, "debug", cfg.Log.Level)
	assert.Equal(t, 8, cfg.Webhook.WorkerPoolSize)
	assert.True(t, cfg.Webhook.AllowPrivateTargets)
}

// TestValidate_InvalidLogLevel: invalid log level surfaces in aggregated error.
func TestValidate_InvalidLogLevel(t *testing.T) {
	clearAllConfigEnv(t)
	t.Setenv("WAMCP_LOG_LEVEL", "silly")

	_, err := Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "WAMCP_LOG_LEVEL")
}

// TestValidate_InvalidWorkerPool: worker pool out of range is flagged.
func TestValidate_InvalidWorkerPool(t *testing.T) {
	clearAllConfigEnv(t)
	t.Setenv("WEBHOOK_WORKER_POOL_SIZE", "0")

	_, err := Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "WEBHOOK_WORKER_POOL_SIZE")
}

// TestValidate_MultipleErrors_Aggregated: multiple invalid fields are reported
// in a single semicolon-joined message.
func TestValidate_MultipleErrors_Aggregated(t *testing.T) {
	clearAllConfigEnv(t)
	t.Setenv("WAMCP_LOG_LEVEL", "silly")
	t.Setenv("WEBHOOK_WORKER_POOL_SIZE", "0")

	_, err := Load()
	require.Error(t, err)
	msg := err.Error()
	assert.Contains(t, msg, "WAMCP_LOG_LEVEL")
	assert.Contains(t, msg, "WEBHOOK_WORKER_POOL_SIZE")
	assert.Contains(t, msg, "; ", "aggregated errors must be separated by '; '")
}

// TestValidate_InvalidMCPPort: non-numeric or out-of-range port is rejected.
func TestValidate_InvalidMCPPort(t *testing.T) {
	clearAllConfigEnv(t)
	t.Setenv("MCP_PORT", "not-a-port")

	_, err := Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "MCP_PORT")
}

// TestBanner_NoSecretValues: Banner names redacted keys but never prints their
// values. Guards threat T-04-06-02 (Information Disclosure).
func TestBanner_NoSecretValues(t *testing.T) {
	clearAllConfigEnv(t)
	t.Setenv("MCP_API_KEY", "sk-secret-abc")

	cfg, err := Load()
	require.NoError(t, err)

	banner := cfg.Banner()
	assert.NotContains(t, banner, "sk-secret-abc",
		"banner must not contain secret value")
	assert.Contains(t, banner, "MCP_API_KEY",
		"banner should list the redacted key name")
	assert.True(t, strings.HasPrefix(banner, "config loaded:"),
		"banner should start with 'config loaded:' prefix, got %q", banner)
}
