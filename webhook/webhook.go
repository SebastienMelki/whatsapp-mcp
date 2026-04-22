package webhook

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"whatsapp-mcp/storage/messaging"
	"whatsapp-mcp/storage/webhooks"

	"github.com/google/uuid"
)

// WebhookPayload represents the JSON structure sent to webhook endpoints.
type WebhookPayload struct {
	ID        string           `json:"id"`         // Event UUID
	EventType string           `json:"event_type"` // "message.received" or "message.sent"
	Timestamp time.Time        `json:"timestamp"`
	Data      MessageEventData `json:"data"`
}

// MessageEventData contains the message event details.
type MessageEventData struct {
	MessageID         string          `json:"message_id"`
	ChatJID           string          `json:"chat_jid"`
	SenderJID         string          `json:"sender_jid"`
	Text              string          `json:"text"`
	Timestamp         time.Time       `json:"timestamp"`
	IsFromMe          bool            `json:"is_from_me"`
	MessageType       string          `json:"message_type"`
	ChatName          string          `json:"chat_name,omitempty"`
	SenderPushName    string          `json:"sender_push_name,omitempty"`
	SenderContactName string          `json:"sender_contact_name,omitempty"`
	IsGroup           bool            `json:"is_group"`
	MediaMetadata     *MediaReference `json:"media_metadata,omitempty"`
}

// MediaReference contains metadata about media attachments.
type MediaReference struct {
	MessageID string `json:"message_id"` // Reference for API fetch
	FileName  string `json:"file_name"`
	FileSize  int64  `json:"file_size"`
	MimeType  string `json:"mime_type"`
	HasMedia  bool   `json:"has_media"`
}

// deliveryTask represents a webhook delivery job.
type deliveryTask struct {
	webhook webhooks.Registration
	payload WebhookPayload
	attempt int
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
func NewWebhookManager(repo webhooks.Repository, config *Config, logger Logger) *WebhookManager {
	ctx, cancel := context.WithCancel(context.Background())

	httpClient := &http.Client{
		Timeout: config.DeliveryTimeout,
		Transport: &http.Transport{
			MaxIdleConns:        100,
			MaxIdleConnsPerHost: 10,
			IdleConnTimeout:     90 * time.Second,
		},
	}

	return &WebhookManager{
		repo:         repo,
		config:       config,
		deliveryChan: make(chan *deliveryTask, config.ChannelBufferSize),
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

// EmitMessageEvent emits a message event to all registered webhooks.
//
// If the manager is already stopping (m.ctx cancelled), this returns nil
// without touching m.deliveryChan. Stop() closes that channel after wg.Wait,
// and a racing whatsmeow event arriving during shutdown would otherwise panic
// with "send on closed channel". The ctx.Done() case inside the select
// handles the window between ctx cancellation and channel close.
func (m *WebhookManager) EmitMessageEvent(msg messaging.MessageWithNames) error {
	// Fast path: if the manager is stopping, don't touch the channel.
	if err := m.ctx.Err(); err != nil {
		return nil
	}

	regs, err := m.repo.ListWebhooks(m.ctx, true) // active only
	if err != nil {
		return err
	}

	payload := m.buildMessagePayload(msg)

	for _, wh := range regs {
		// Filter by event types using prefix-match semantics: a consumer
		// registered with "message" receives all "message.*" events.
		if !matchesEventType(wh.EventTypes, payload.EventType) {
			continue
		}

		// Enqueue delivery task (non-blocking)
		task := &deliveryTask{
			webhook: wh,
			payload: payload,
			attempt: 1,
		}

		select {
		case m.deliveryChan <- task:
			// Enqueued successfully
		case <-m.ctx.Done():
			// Manager is shutting down; abandon remaining webhooks.
			return nil
		default:
			// Channel full - log warning but don't block message processing
			m.log.Printf("Warning: Webhook delivery queue full, dropping event for webhook %s", wh.ID)
		}
	}

	return nil
}

// buildMessagePayload converts a messaging message to a webhook payload.
func (m *WebhookManager) buildMessagePayload(msg messaging.MessageWithNames) WebhookPayload {
	eventType := "message.received"
	if msg.IsFromMe {
		eventType = "message.sent"
	}

	data := MessageEventData{
		MessageID:         msg.ID,
		ChatJID:           msg.ChatJID,
		SenderJID:         msg.SenderJID,
		Text:              msg.Text,
		Timestamp:         msg.Timestamp,
		IsFromMe:          msg.IsFromMe,
		MessageType:       msg.MessageType,
		ChatName:          msg.ChatName,
		SenderPushName:    msg.SenderPushName,
		SenderContactName: msg.SenderContactName,
		IsGroup:           strings.Contains(msg.ChatJID, "@g.us"),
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

	return WebhookPayload{
		ID:        uuid.New().String(),
		EventType: eventType,
		Timestamp: time.Now(),
		Data:      data,
	}
}

// worker processes delivery tasks from the queue.
func (m *WebhookManager) worker(id int) {
	defer m.wg.Done()

	m.log.Printf("Worker %d started", id)

	for {
		select {
		case task := <-m.deliveryChan:
			m.log.Printf("Worker %d processing webhook %s", id, task.webhook.ID)
			if err := m.deliverWebhook(task.webhook, task.payload, task.attempt); err != nil {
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
	return m.deliverWebhook(webhook, payload, 1)
}
