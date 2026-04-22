// Package webhooks provides the webhooks domain's storage boundary.
// Upper layers (webhook/ manager and handler) depend on the Repository interface
// defined here — never on *sql.DB or sqlcgen types directly.
package webhooks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"whatsapp-mcp/storage/webhooks/sqlcgen"
)

// Registration is the webhook endpoint registration domain type.
// Field names are preserved 1:1 with the legacy storage.WebhookRegistration
// for caller migration (D-12).
type Registration struct {
	ID         string
	URL        string
	Secret     string   // HMAC signing secret (optional)
	EventTypes []string // JSON-encoded in DB; marshaled on write, unmarshaled on read
	Active     bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// DeliveryAttempt represents a webhook delivery attempt.
// Field names preserved from legacy storage.DeliveryAttempt.
type DeliveryAttempt struct {
	WebhookID     string
	PayloadID     string
	EventType     string
	AttemptNumber int
	StatusCode    int
	Success       bool
	Error         string
	AttemptedAt   time.Time
}

// DeliveryStats holds statistics about webhook deliveries for a given time window.
// Field names preserved from legacy storage.DeliveryStats.
type DeliveryStats struct {
	TotalDeliveries      int
	SuccessfulDeliveries int
	FailedDeliveries     int
	SuccessRate          float64
	LastDeliveryAt       *time.Time
	LastFailureAt        *time.Time
}

// Repository defines the storage boundary for webhook operations.
// Callers (webhook/*, mcp/*) depend on this interface; the concrete
// *sql.DB never leaks beyond this package.
type Repository interface {
	CreateWebhook(ctx context.Context, reg Registration) error
	UpsertWebhook(ctx context.Context, reg Registration) error
	GetWebhook(ctx context.Context, id string) (*Registration, error)
	ListWebhooks(ctx context.Context, activeOnly bool) ([]Registration, error)
	UpdateWebhook(ctx context.Context, reg Registration) error
	DeleteWebhook(ctx context.Context, id string) error
	RecordDelivery(ctx context.Context, attempt DeliveryAttempt) error
	GetDeliveryStats(ctx context.Context, webhookID string, since time.Time) (*DeliveryStats, error)
}

type repository struct {
	db *sql.DB
	q  *sqlcgen.Queries
}

// NewRepository constructs a Repository backed by the given *sql.DB.
// The caller (main.go) is responsible for opening and closing the DB.
func NewRepository(db *sql.DB) Repository {
	return &repository{db: db, q: sqlcgen.New(db)}
}

// CreateWebhook inserts a new webhook registration.
func (r *repository) CreateWebhook(ctx context.Context, reg Registration) error {
	eventTypesJSON, err := json.Marshal(reg.EventTypes)
	if err != nil {
		return fmt.Errorf("failed to marshal event types: %w", err)
	}

	if err := r.q.CreateWebhook(ctx, sqlcgen.CreateWebhookParams{
		ID:         reg.ID,
		Url:        reg.URL,
		Secret:     sql.NullString{String: reg.Secret, Valid: reg.Secret != ""},
		EventTypes: string(eventTypesJSON),
		Active:     reg.Active,
		CreatedAt:  reg.CreatedAt.Unix(),
		UpdatedAt:  reg.UpdatedAt.Unix(),
	}); err != nil {
		return fmt.Errorf("failed to create webhook: %w", err)
	}

	return nil
}

// UpsertWebhook inserts a new webhook or updates an existing one if the ID already exists.
func (r *repository) UpsertWebhook(ctx context.Context, reg Registration) error {
	eventTypesJSON, err := json.Marshal(reg.EventTypes)
	if err != nil {
		return fmt.Errorf("failed to marshal event types: %w", err)
	}

	if err := r.q.UpsertWebhook(ctx, sqlcgen.UpsertWebhookParams{
		ID:         reg.ID,
		Url:        reg.URL,
		Secret:     sql.NullString{String: reg.Secret, Valid: reg.Secret != ""},
		EventTypes: string(eventTypesJSON),
		Active:     reg.Active,
		CreatedAt:  reg.CreatedAt.Unix(),
		UpdatedAt:  reg.UpdatedAt.Unix(),
	}); err != nil {
		return fmt.Errorf("failed to upsert webhook: %w", err)
	}

	return nil
}

// GetWebhook retrieves a webhook by ID.
// Returns "webhook not found: <id>" on sql.ErrNoRows — callers depend on this
// exact error string (differs from messaging's nil, nil convention; see RESEARCH §Security Domain).
func (r *repository) GetWebhook(ctx context.Context, id string) (*Registration, error) {
	row, err := r.q.GetWebhook(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("webhook not found: %s", id)
		}
		return nil, fmt.Errorf("failed to get webhook: %w", err)
	}

	return fromRow(row)
}

// ListWebhooks retrieves all webhooks, optionally filtering to active only.
func (r *repository) ListWebhooks(ctx context.Context, activeOnly bool) ([]Registration, error) {
	var rows []sqlcgen.WebhookRegistration
	var err error

	if activeOnly {
		rows, err = r.q.ListActiveWebhooks(ctx)
	} else {
		rows, err = r.q.ListWebhooks(ctx)
	}

	if err != nil {
		return nil, fmt.Errorf("failed to list webhooks: %w", err)
	}

	result := make([]Registration, 0, len(rows))
	for _, row := range rows {
		reg, err := fromRow(row)
		if err != nil {
			return nil, err // already wrapped inside fromRow
		}
		result = append(result, *reg)
	}

	return result, nil
}

// UpdateWebhook updates an existing webhook registration.
// Returns "webhook not found: <id>" when no rows were affected (:execrows check).
func (r *repository) UpdateWebhook(ctx context.Context, reg Registration) error {
	eventTypesJSON, err := json.Marshal(reg.EventTypes)
	if err != nil {
		return fmt.Errorf("failed to marshal event types: %w", err)
	}

	rows, err := r.q.UpdateWebhook(ctx, sqlcgen.UpdateWebhookParams{
		Url:        reg.URL,
		Secret:     sql.NullString{String: reg.Secret, Valid: reg.Secret != ""},
		EventTypes: string(eventTypesJSON),
		Active:     reg.Active,
		UpdatedAt:  reg.UpdatedAt.Unix(),
		ID:         reg.ID,
	})
	if err != nil {
		return fmt.Errorf("failed to update webhook: %w", err)
	}

	if rows == 0 {
		return fmt.Errorf("webhook not found: %s", reg.ID)
	}

	return nil
}

// DeleteWebhook removes a webhook registration.
// Returns "webhook not found: <id>" when no rows were affected (:execrows check).
func (r *repository) DeleteWebhook(ctx context.Context, id string) error {
	rows, err := r.q.DeleteWebhook(ctx, id)
	if err != nil {
		return fmt.Errorf("failed to delete webhook: %w", err)
	}

	if rows == 0 {
		return fmt.Errorf("webhook not found: %s", id)
	}

	return nil
}

// RecordDelivery logs a webhook delivery attempt.
func (r *repository) RecordDelivery(ctx context.Context, attempt DeliveryAttempt) error {
	statusCode := sql.NullInt64{Int64: int64(attempt.StatusCode), Valid: attempt.StatusCode > 0}
	errStr := sql.NullString{String: attempt.Error, Valid: attempt.Error != ""}

	if err := r.q.RecordDelivery(ctx, sqlcgen.RecordDeliveryParams{
		WebhookID:     attempt.WebhookID,
		PayloadID:     attempt.PayloadID,
		EventType:     attempt.EventType,
		AttemptNumber: int64(attempt.AttemptNumber),
		StatusCode:    statusCode,
		Success:       attempt.Success,
		Error:         errStr,
		AttemptedAt:   attempt.AttemptedAt.Unix(),
	}); err != nil {
		return fmt.Errorf("failed to record delivery: %w", err)
	}

	return nil
}

// GetDeliveryStats retrieves delivery statistics for a webhook since the given time.
// Note: Delivery records are retained indefinitely for audit purposes.
// TODO: implements a cleanup job if storage becomes a concern (e.g., delete records older than 90 days).
func (r *repository) GetDeliveryStats(ctx context.Context, webhookID string, since time.Time) (*DeliveryStats, error) {
	row, err := r.q.GetDeliveryStats(ctx, sqlcgen.GetDeliveryStatsParams{
		WebhookID:   webhookID,
		AttemptedAt: since.Unix(),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get delivery stats: %w", err)
	}

	// sqlc v1.30.0 emits SUM(CASE WHEN ...) aggregates as sql.NullFloat64 for SQLite.
	// Unwrap directly — no speculative type switch needed (shape pinned at generation time).
	stats := &DeliveryStats{
		TotalDeliveries: int(row.Total),
	}

	if row.Successful.Valid {
		stats.SuccessfulDeliveries = int(row.Successful.Float64)
	}
	if row.Failed.Valid {
		stats.FailedDeliveries = int(row.Failed.Float64)
	}

	if stats.TotalDeliveries > 0 {
		stats.SuccessRate = float64(stats.SuccessfulDeliveries) / float64(stats.TotalDeliveries) * 100
	}

	// LastDelivery and LastFailure are emitted as interface{} by sqlc for MAX(CASE...) aggregates.
	// They hold nil when no matching rows exist, or int64 (unix seconds) when valid.
	if row.LastDelivery != nil {
		if ts, ok := row.LastDelivery.(int64); ok {
			t := time.Unix(ts, 0)
			stats.LastDeliveryAt = &t
		}
	}
	if row.LastFailure != nil {
		if ts, ok := row.LastFailure.(int64); ok {
			t := time.Unix(ts, 0)
			stats.LastFailureAt = &t
		}
	}

	return stats, nil
}

// fromRow converts a sqlcgen.WebhookRegistration to the domain Registration type.
// Handles:
// - Secret: sql.NullString → string (empty string when not set)
// - EventTypes: JSON TEXT → []string (unmarshal)
// - Timestamps: int64 Unix seconds → time.Time
func fromRow(row sqlcgen.WebhookRegistration) (*Registration, error) {
	var eventTypes []string
	if err := json.Unmarshal([]byte(row.EventTypes), &eventTypes); err != nil {
		return nil, fmt.Errorf("failed to unmarshal event types: %w", err)
	}

	secret := ""
	if row.Secret.Valid {
		secret = row.Secret.String
	}

	return &Registration{
		ID:         row.ID,
		URL:        row.Url,
		Secret:     secret,
		EventTypes: eventTypes,
		Active:     row.Active,
		CreatedAt:  time.Unix(row.CreatedAt, 0),
		UpdatedAt:  time.Unix(row.UpdatedAt, 0),
	}, nil
}
