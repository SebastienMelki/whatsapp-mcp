// Package config is the single place where environment variables are read.
// It exposes a typed Config loaded once via Load(). Callers receive sub-structs
// rather than calling os.Getenv directly.
//
// Env var naming:
//   - New fields introduced in Phase 4+ use the WAMCP_* prefix (e.g.
//     WAMCP_LOG_FORMAT, WAMCP_LOG_LEVEL, WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS).
//   - Existing fields keep their historical names for backward compat
//     (e.g. WEBHOOK_URL, WEBHOOK_MAX_RETRIES, WHATSAPP_DB_PATH,
//     WHATSAPP_HISTORY_DOWNLOAD_WORKERS, MCP_API_KEY, MCP_PORT, TIMEZONE).
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// Config is the typed application configuration, loaded once at startup via
// Load(). Sub-structs group related fields so callers can receive a narrow
// slice (e.g. WebhookConfig) rather than the whole blob.
type Config struct {
	DB       DBConfig
	Webhook  WebhookConfig
	WhatsApp WhatsAppConfig
	Log      LogConfig
	MCP      MCPConfig
}

// LogConfig holds logging-related settings. Both fields are WAMCP_* prefixed
// because they are new in Phase 4.
type LogConfig struct {
	Format string // WAMCP_LOG_FORMAT: "json" | "text" (default "text")
	Level  string // WAMCP_LOG_LEVEL: debug|info|warn|error (default "info")
}

// WebhookConfig groups webhook delivery settings. Historical env var names are
// preserved for backward compatibility; AllowPrivateTargets is the only new
// WAMCP_* field and replaces the direct env read introduced as a shim in 04-05.
type WebhookConfig struct {
	PrimaryURL          string          // WEBHOOK_URL (no default)
	MaxRetries          int             // WEBHOOK_MAX_RETRIES (default 3)
	DeliveryTimeout     time.Duration   // WEBHOOK_TIMEOUT_SECONDS (default 10s)
	WorkerPoolSize      int             // WEBHOOK_WORKER_POOL_SIZE (default 3)
	ChannelBufferSize   int             // not envable; default 100
	AllowPrivateTargets bool            // WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS (default false)
	RetryBackoff        []time.Duration // hardcoded {0, 5s, 15s}
}

// DBConfig holds database settings.
type DBConfig struct {
	Path string // WHATSAPP_DB_PATH (no default — paths package supplies a fallback elsewhere)
}

// WhatsAppConfig holds whatsapp-layer settings sourced from the environment.
// The whatsapp package still owns its own MediaConfig; these fields are the
// subset that historically scattered through main.go.
type WhatsAppConfig struct {
	DBPath                 string // WHATSAPP_DB_PATH
	HistoryDownloadWorkers int    // WHATSAPP_HISTORY_DOWNLOAD_WORKERS (default 5)
	Timezone               string // TIMEZONE (default "UTC")
}

// MCPConfig holds MCP server settings.
type MCPConfig struct {
	APIKey string // MCP_API_KEY (no default — main.go logs a warning + uses insecure placeholder)
	Port   string // MCP_PORT (default "8080")
}

// Load reads .env (if present), then env vars, validates, and returns the
// config. On any invalid value it returns a single-line actionable error
// suitable for log.Fatal at startup.
func Load() (*Config, error) {
	_ = godotenv.Load() // .env is optional; ignore if missing

	cfg := &Config{
		Log: LogConfig{
			Format: GetEnv("WAMCP_LOG_FORMAT", "text"),
			Level:  GetEnv("WAMCP_LOG_LEVEL", "info"),
		},
		Webhook: WebhookConfig{
			PrimaryURL:          os.Getenv("WEBHOOK_URL"),
			MaxRetries:          GetEnvInt("WEBHOOK_MAX_RETRIES", 3),
			DeliveryTimeout:     time.Duration(GetEnvInt("WEBHOOK_TIMEOUT_SECONDS", 10)) * time.Second,
			WorkerPoolSize:      GetEnvInt("WEBHOOK_WORKER_POOL_SIZE", 3),
			ChannelBufferSize:   100,
			AllowPrivateTargets: GetEnvBool("WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS", false),
			RetryBackoff:        []time.Duration{0, 5 * time.Second, 15 * time.Second},
		},
		DB: DBConfig{
			Path: os.Getenv("WHATSAPP_DB_PATH"),
		},
		WhatsApp: WhatsAppConfig{
			DBPath:                 os.Getenv("WHATSAPP_DB_PATH"),
			HistoryDownloadWorkers: GetEnvInt("WHATSAPP_HISTORY_DOWNLOAD_WORKERS", 5),
			Timezone:               GetEnv("TIMEZONE", "UTC"),
		},
		MCP: MCPConfig{
			APIKey: os.Getenv("MCP_API_KEY"),
			Port:   GetEnv("MCP_PORT", "8080"),
		},
	}

	// Cap MaxRetries to the length of RetryBackoff to prevent array out of
	// bounds (matches pre-04-06 webhook.LoadConfig semantics).
	if cfg.Webhook.MaxRetries > len(cfg.Webhook.RetryBackoff) {
		cfg.Webhook.MaxRetries = len(cfg.Webhook.RetryBackoff)
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Validate aggregates every validation error into a single semicolon-joined
// message prefixed with "config: ". Empty input means "fall back to default";
// only values that are *present and wrong* generate errors.
func (c *Config) Validate() error {
	var errs []string

	switch strings.ToLower(c.Log.Level) {
	case "debug", "info", "warn", "error":
	default:
		errs = append(errs, fmt.Sprintf("WAMCP_LOG_LEVEL must be debug|info|warn|error, got %q", c.Log.Level))
	}

	switch strings.ToLower(c.Log.Format) {
	case "json", "text":
	default:
		errs = append(errs, fmt.Sprintf("WAMCP_LOG_FORMAT must be json|text, got %q", c.Log.Format))
	}

	if c.Webhook.WorkerPoolSize < 1 || c.Webhook.WorkerPoolSize > 64 {
		errs = append(errs, fmt.Sprintf("WEBHOOK_WORKER_POOL_SIZE must be in [1,64], got %d", c.Webhook.WorkerPoolSize))
	}

	if c.Webhook.DeliveryTimeout <= 0 {
		errs = append(errs, fmt.Sprintf("WEBHOOK_TIMEOUT_SECONDS must be > 0, got %s", c.Webhook.DeliveryTimeout))
	}

	if c.MCP.Port != "" {
		p, err := strconv.Atoi(c.MCP.Port)
		if err != nil || p < 1 || p > 65535 {
			errs = append(errs, fmt.Sprintf("MCP_PORT must be an integer in [1,65535], got %q", c.MCP.Port))
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("config: %s", strings.Join(errs, "; "))
	}
	return nil
}

// Banner returns a single-line redacted summary suitable for startup logs.
// It lists secret-bearing env var *names* in the redacted= slice but NEVER
// their values (guards threat T-04-06-02).
func (c *Config) Banner() string {
	redacted := []string{"MCP_API_KEY", "WEBHOOK_SECRET"}
	return fmt.Sprintf(
		"config loaded: log_format=%s log_level=%s webhook_workers=%d allow_private=%t redacted=%v",
		c.Log.Format, c.Log.Level, c.Webhook.WorkerPoolSize, c.Webhook.AllowPrivateTargets, redacted,
	)
}
