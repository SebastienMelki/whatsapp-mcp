package webhook

import "context"

// WebhookEmitter is the minimal outgoing-webhook surface used by upper layers
// (whatsapp.Client, mcp/). Callers pass the typed EventType + any payload;
// the emitter serializes + dispatches. The implementation is *WebhookManager.
type WebhookEmitter interface {
	Emit(ctx context.Context, evt EventType, payload any) error
}

// Compile-time assertion that WebhookManager satisfies WebhookEmitter.
// Emit is implemented on WebhookManager in webhook/webhook.go (plan 04-03).
var _ WebhookEmitter = (*WebhookManager)(nil)
