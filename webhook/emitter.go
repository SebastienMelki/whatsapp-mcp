package webhook

import "context"

// WebhookEmitter is the minimal outgoing-webhook surface used by upper layers
// (whatsapp.Client, mcp/). Callers pass the typed EventType + any payload;
// the emitter serializes + dispatches. The implementation is *WebhookManager.
type WebhookEmitter interface {
	Emit(ctx context.Context, evt EventType, payload any) error
}

// Compile-time assertion that WebhookManager satisfies WebhookEmitter.
// NOTE: Emit is implemented on WebhookManager in plan 04-03; until then this
// assertion is commented out to keep the tree green. Uncomment in 04-03.
// var _ WebhookEmitter = (*WebhookManager)(nil)
