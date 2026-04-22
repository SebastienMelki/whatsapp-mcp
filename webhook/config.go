package webhook

import "whatsapp-mcp/config"

// Config is retained as a package-local alias for config.WebhookConfig so that
// existing webhook-internal tests and type references keep compiling unchanged
// while the canonical source of truth lives under the central typed config
// (plan 04-06, D-6). New code should prefer config.WebhookConfig directly.
//
// Deprecated: use config.WebhookConfig.
type Config = config.WebhookConfig
