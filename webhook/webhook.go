package webhook

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"whatsapp-mcp/config"
	"whatsapp-mcp/storage/messaging"
	"whatsapp-mcp/storage/webhooks"
	"whatsapp-mcp/whatsapp"

	"github.com/google/uuid"
)

// Compile-time assertion that the package-local Config alias still resolves
// to the central config.WebhookConfig type (plan 04-06). If the alias ever
// drifts (accidental type redeclaration), this line fails to build.
var _ config.WebhookConfig = config.WebhookConfig{}

// Payload types (WebhookPayload, MessageEventData, MediaReference) and their
// aliases (MessageReceivedPayload, MessageSentPayload) live in
// webhook/payloads_message.go per D-8 (per-category payload files with godoc
// JSON examples).

// deliveryTask represents a webhook delivery job.
//
// correlationID carries the ingress-side correlation id across the worker
// goroutine boundary (Pitfall 6). worker() reconstructs a context that
// contains this id via whatsapp.WithCorrelationID(m.ctx, task.correlationID)
// before invoking deliverWebhook, so every delivery log line carries the
// same correlation_id as the originating event — even though m.ctx is the
// long-lived manager context and does not itself carry the id.
type deliveryTask struct {
	webhook        webhooks.Registration
	payload        WebhookPayload
	attempt        int
	correlationID  string
}

// Logger defines the logging interface for the webhook manager.
type Logger interface {
	Printf(format string, v ...any)
	Println(v ...any)
}

// WebhookManager manages webhook deliveries with retry logic.
type WebhookManager struct {
	repo         webhooks.Repository
	config       *Config
	deliveryChan chan *deliveryTask
	httpClient   *http.Client
	ctx          context.Context
	cancel       context.CancelFunc
	wg           sync.WaitGroup
	log          Logger
}

// NewWebhookManager creates a new webhook manager.
//
// The HTTP client used for delivery is built by newSafeHTTPClient with the
// production default resolver (nil → net.DefaultResolver.LookupIP). The
// AllowPrivateTargets flag (cfg.AllowPrivateTargets, aka
// config.WebhookConfig.AllowPrivateTargets, default false) disables the SSRF
// blocklist for local development; when true, a WARN line is emitted at
// startup.
func NewWebhookManager(repo webhooks.Repository, cfg *Config, logger Logger) *WebhookManager {
	return newWebhookManagerWithResolver(repo, cfg, logger, resolveAllowPrivateTargets(cfg, logger), nil)
}

// resolveAllowPrivateTargets reads the flag directly from the typed
// config.WebhookConfig and emits a WARN line if the SSRF escape hatch is
// active. Production callers populate this via config.Load(); tests set it
// inline on the Config literal. Test seams that call
// newWebhookManagerWithResolver bypass this helper and pass the flag
// explicitly.
func resolveAllowPrivateTargets(cfg *Config, logger Logger) bool {
	if cfg.AllowPrivateTargets && logger != nil {
		// WARN: private/internal targets enabled — intended for local dev only.
		// Plan 04-07 migrates this to structured slog.
		logger.Printf("WARN: WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS=true — webhook SSRF blocklist disabled")
	}
	return cfg.AllowPrivateTargets
}

// newWebhookManagerWithResolver is the test seam used by delivery_ssrf_test.go
// to inject a stub resolver without mutating package state. Production code
// reaches this through NewWebhookManager with resolver=nil.
func newWebhookManagerWithResolver(repo webhooks.Repository, cfg *Config, logger Logger, allowPrivate bool, resolver ipResolver) *WebhookManager {
	// cancel is retained on WebhookManager.cancel and invoked by Stop();
	// G118 cannot see the cross-method lifecycle wiring.
	ctx, cancel := context.WithCancel(context.Background()) //nolint:gosec // G118: cancel stored on manager.cancel, invoked in Stop()

	httpClient := newSafeHTTPClient(cfg.DeliveryTimeout, allowPrivate, resolver)

	return &WebhookManager{
		repo:         repo,
		config:       cfg,
		deliveryChan: make(chan *deliveryTask, cfg.ChannelBufferSize),
		httpClient:   httpClient,
		ctx:          ctx,
		cancel:       cancel,
		log:          logger,
	}
}

// Start launches the webhook delivery workers.
func (m *WebhookManager) Start() {
	for i := 0; i < m.config.WorkerPoolSize; i++ {
		m.wg.Add(1)
		go m.worker(i)
	}
	m.log.Printf("Started %d webhook delivery workers", m.config.WorkerPoolSize)
}

// Stop gracefully shuts down the webhook manager.
//
// Ordering (D-16): cancel context → drain in-flight workers AND retry
// goroutines via wg.Wait → close the delivery channel. Closing the channel
// BEFORE wg.Wait would race with in-flight retry goroutines whose
// `m.deliveryChan <- t` send case had already been selected — see
// TestWebhookManager_Stop_DoesNotPanicOnInFlightRetry.
func (m *WebhookManager) Stop() {
	m.log.Println("Stopping webhook manager...")
	m.cancel() // Signal workers + retry goroutines to stop

	// Wait for workers AND retry goroutines (now tracked on m.wg) to finish (with timeout)
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		m.log.Println("All webhook workers stopped gracefully")
	case <-time.After(30 * time.Second):
		m.log.Println("Warning: Webhook workers did not stop within timeout")
	}

	// Now safe to close — no goroutine is still trying to send on m.deliveryChan.
	close(m.deliveryChan)
}

// Emit is the canonical outgoing-webhook path: build an envelope around the
// typed event + payload and dispatch to every registered webhook whose
// event_types filter matches. Returns nil without touching the delivery
// channel if the manager is already stopping (m.ctx cancelled) so that a
// racing event arriving during shutdown does not panic with "send on closed
// channel".
//
// EmitMessageEvent is a thin shim over this method; new call sites should use
// Emit directly.
func (m *WebhookManager) Emit(ctx context.Context, evt EventType, payload any) error {
	// Fast path: if the manager is stopping, don't touch the channel.
	if err := m.ctx.Err(); err != nil {
		return nil
	}

	wp := WebhookPayload{
		ID:        uuid.New().String(),
		EventType: evt,
		Timestamp: time.Now(),
		Data:      payload,
	}
	return m.dispatch(ctx, wp)
}

// dispatch fans a constructed WebhookPayload out to every registered webhook
// whose event_types filter matches. Used by both Emit (new canonical) and
// EmitMessageEvent (deprecated shim).
//
// The caller's correlation id (if any) is captured from ctx and stashed on
// each deliveryTask so the worker pool can reattach it post-hand-off
// (Pitfall 6).
func (m *WebhookManager) dispatch(ctx context.Context, payload WebhookPayload) error {
	regs, err := m.repo.ListWebhooks(m.ctx, true) // active only
	if err != nil {
		return err
	}

	correlationID := whatsapp.CorrelationIDFromContext(ctx)

	eventTypeStr := string(payload.EventType)
	for _, wh := range regs {
		// Filter by event types using prefix-match semantics: a consumer
		// registered with "message" receives all "message.*" events.
		if !matchesEventType(wh.EventTypes, eventTypeStr) {
			continue
		}

		task := &deliveryTask{
			webhook:       wh,
			payload:       payload,
			attempt:       1,
			correlationID: correlationID,
		}

		select {
		case m.deliveryChan <- task:
			// Enqueued successfully
		case <-m.ctx.Done():
			// Manager is shutting down; abandon remaining webhooks.
			return nil
		default:
			// Channel full - log warning but don't block event processing
			m.log.Printf("Warning: Webhook delivery queue full, dropping event for webhook %s", wh.ID)
		}
	}

	return nil
}

// EmitMessageEvent emits a message event to all registered webhooks.
//
// Deprecated: use Emit(ctx, EventType, any) directly. This method is kept as
// a thin shim over Emit so existing whatsapp/ callers keep compiling
// unchanged.
func (m *WebhookManager) EmitMessageEvent(msg messaging.MessageWithNames) error {
	evt, data := buildMessagePayload(msg)
	return m.Emit(m.ctx, evt, data)
}

// EmitEvent is the domain-facing shim over Emit that accepts a plain string
// event type. It exists so the whatsapp package's WebhookManager interface
// can reference a `string` event type parameter without importing this
// package (whatsapp <- webhook, never the reverse). Callers inside this
// package should keep using Emit directly with the typed EventType.
func (m *WebhookManager) EmitEvent(ctx context.Context, eventType string, payload any) error {
	return m.Emit(ctx, EventType(eventType), payload)
}

// buildMessagePayload converts a messaging message to a typed event +
// MessageEventData pair. Pure function — no manager state required.
func buildMessagePayload(msg messaging.MessageWithNames) (EventType, MessageEventData) {
	evt := EventMessageReceived
	if msg.IsFromMe {
		evt = EventMessageSent
	}

	data := MessageEventData{
		MessageID:           msg.ID,
		ChatJID:             msg.ChatJID,
		SenderJID:           msg.SenderJID,
		Text:                msg.Text,
		Timestamp:           msg.Timestamp,
		IsFromMe:            msg.IsFromMe,
		MessageType:         msg.MessageType,
		ChatName:            msg.ChatName,
		SenderPushName:      msg.SenderPushName,
		SenderContactName:   msg.SenderContactName,
		IsGroup:             strings.Contains(msg.ChatJID, "@g.us"),
		QuotedMessageID:     msg.QuotedMessageID,
		IsViewOnce:          msg.IsViewOnce,
		IsEphemeral:         msg.IsEphemeral,
		EphemeralExpiration: msg.EphemeralExpiration,
		VCardContent:        msg.VCardContent,
		LocationLat:         msg.LocationLat,
		LocationLng:         msg.LocationLng,
		LocationName:        msg.LocationName,
		LocationAddress:     msg.LocationAddress,
	}

	// Add media metadata if present
	if msg.MediaMetadata != nil {
		data.MediaMetadata = &MediaReference{
			MessageID: msg.MediaMetadata.MessageID,
			FileName:  msg.MediaMetadata.FileName,
			FileSize:  msg.MediaMetadata.FileSize,
			MimeType:  msg.MediaMetadata.MimeType,
			HasMedia:  msg.MediaMetadata.FilePath != "",
		}
	}

	return evt, data
}

// worker processes delivery tasks from the queue.
//
// Pitfall 6 guard: m.ctx is the long-lived manager context and does not carry
// per-event correlation ids. Before invoking deliverWebhook we reconstruct a
// child ctx carrying task.correlationID (captured at dispatch time) so every
// downstream slog call site inside deliverWebhook surfaces the originating
// event's correlation_id attribute.
func (m *WebhookManager) worker(id int) {
	defer m.wg.Done()

	m.log.Printf("Worker %d started", id)

	for {
		select {
		case task := <-m.deliveryChan:
			m.log.Printf("Worker %d processing webhook %s", id, task.webhook.ID)
			ctx := whatsapp.WithCorrelationID(m.ctx, task.correlationID)
			if err := m.deliverWebhook(ctx, task.webhook, task.payload, task.attempt); err != nil {
				// Schedule retry if attempts remain and backoff configuration is available
				if task.attempt < m.config.MaxRetries && task.attempt < len(m.config.RetryBackoff) {
					backoff := m.config.RetryBackoff[task.attempt]
					task.attempt++

					// Schedule the retry without blocking this worker goroutine.
					// Track on m.wg so Stop() drains in-flight retries before closing the channel.
					m.wg.Add(1)
					go func(t *deliveryTask, delay time.Duration) {
						defer m.wg.Done()
						select {
						case <-time.After(delay):
							// Only enqueue if context is still active.
							select {
							case m.deliveryChan <- t:
								// retry enqueued
							case <-m.ctx.Done():
								// context canceled; stop processing
							}
						case <-m.ctx.Done():
							// context canceled during backoff
						}
					}(task, backoff)
				}
			}
		case <-m.ctx.Done():
			return
		}
	}
}

// contains checks if a slice contains a specific string.
func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}

// matchesEventType implements the prefix-match filter semantics documented in
// CLAUDE.md: a consumer registered with "message" receives all "message.*"
// events. A registered entry matches eventType if it equals eventType
// exactly, or if eventType begins with the registered entry followed by a
// "." (e.g. registered "message" matches "message.received",
// "message.reaction", etc.).
func matchesEventType(registered []string, eventType string) bool {
	for _, r := range registered {
		if r == eventType || strings.HasPrefix(eventType, r+".") {
			return true
		}
	}
	return false
}

// TestDelivery sends a test webhook payload for manual testing purposes.
// This is a synchronous operation that bypasses the worker queue.
func (m *WebhookManager) TestDelivery(webhook webhooks.Registration, payload WebhookPayload) error {
	return m.deliverWebhook(m.ctx, webhook, payload, 1)
}
