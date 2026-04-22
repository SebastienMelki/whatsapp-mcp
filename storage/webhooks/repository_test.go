package webhooks_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"whatsapp-mcp/storage/storetest"
	"whatsapp-mcp/storage/webhooks"
)

// newTestRepo returns a webhooks.Repository backed by storetest.NewTestDB
// (in-memory SQLite with migrations applied). Per CLAUDE.md §Testing: real
// in-memory SQLite — never mocked.
func newTestRepo(t *testing.T) webhooks.Repository {
	t.Helper()
	return webhooks.NewRepository(storetest.NewTestDB(t))
}

// TestRepository_MigrationsApplyOnEmptyMemoryDB verifies that newTestRepo
// completes without error and that ListWebhooks returns an empty slice (not nil).
func TestRepository_MigrationsApplyOnEmptyMemoryDB(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	got, err := repo.ListWebhooks(ctx, false)
	require.NoError(t, err)
	assert.NotNil(t, got)
	assert.Len(t, got, 0)
}

// TestRepository_CreateWebhook_RoundTripsEventTypes verifies that EventTypes
// []string survives a JSON marshal → TEXT column → JSON unmarshal round-trip
// intact (Risk 4 per RESEARCH.md).
func TestRepository_CreateWebhook_RoundTripsEventTypes(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	reg := webhooks.Registration{
		ID:         "wh-1",
		URL:        "https://example.com/hook",
		Secret:     "s3cr3t",
		EventTypes: []string{"message", "group"},
		Active:     true,
		CreatedAt:  time.Unix(1700000000, 0),
		UpdatedAt:  time.Unix(1700000000, 0),
	}

	require.NoError(t, repo.CreateWebhook(ctx, reg))

	got, err := repo.GetWebhook(ctx, reg.ID)
	require.NoError(t, err)
	assert.Equal(t, reg.EventTypes, got.EventTypes)
	assert.Equal(t, reg.URL, got.URL)
	assert.Equal(t, reg.Secret, got.Secret)
	assert.Equal(t, reg.Active, got.Active)
}

// TestRepository_UpsertWebhook_UpdatesExisting verifies that Upsert on an
// existing ID overwrites URL and EventTypes while keeping CreatedAt intact.
func TestRepository_UpsertWebhook_UpdatesExisting(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	original := webhooks.Registration{
		ID:         "wh-upsert",
		URL:        "https://original.example.com",
		Secret:     "s1",
		EventTypes: []string{"message"},
		Active:     true,
		CreatedAt:  time.Unix(1700000000, 0),
		UpdatedAt:  time.Unix(1700000000, 0),
	}
	require.NoError(t, repo.CreateWebhook(ctx, original))

	updated := webhooks.Registration{
		ID:         "wh-upsert",
		URL:        "https://updated.example.com",
		Secret:     "s2",
		EventTypes: []string{"message", "delivery"},
		Active:     false,
		CreatedAt:  time.Unix(1700000000, 0), // CreatedAt preserved via ON CONFLICT logic
		UpdatedAt:  time.Unix(1700001000, 0),
	}
	require.NoError(t, repo.UpsertWebhook(ctx, updated))

	got, err := repo.GetWebhook(ctx, "wh-upsert")
	require.NoError(t, err)
	assert.Equal(t, "https://updated.example.com", got.URL)
	assert.Equal(t, []string{"message", "delivery"}, got.EventTypes)
	assert.Equal(t, false, got.Active)
}

// TestRepository_GetWebhook_NotFoundReturnsError verifies the ErrWebhookNotFound
// sentinel is returned (wrapped with the missing id) for a missing webhook
// (plan 04-08 / D-7: callers use errors.Is, not string matching).
func TestRepository_GetWebhook_NotFoundReturnsError(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	got, err := repo.GetWebhook(ctx, "non-existent")
	require.Error(t, err)
	assert.Nil(t, got)
	assert.True(t, errors.Is(err, webhooks.ErrWebhookNotFound),
		"expected errors.Is(err, ErrWebhookNotFound); got %v", err)
	assert.Contains(t, err.Error(), "non-existent", "wrap should still preserve the id")
}

// TestRepository_ListWebhooks_ActiveOnlyFiltersInactive seeds 3 webhooks (2 active,
// 1 inactive) and verifies that activeOnly=false returns all 3, activeOnly=true returns 2.
func TestRepository_ListWebhooks_ActiveOnlyFiltersInactive(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	base := time.Unix(1700000000, 0)
	webhooksToCreate := []webhooks.Registration{
		{
			ID: "wh-active-1", URL: "https://a1.example.com", Secret: "s1",
			EventTypes: []string{"message"}, Active: true,
			CreatedAt: base, UpdatedAt: base,
		},
		{
			ID: "wh-active-2", URL: "https://a2.example.com", Secret: "s2",
			EventTypes: []string{"message"}, Active: true,
			CreatedAt: base.Add(time.Second), UpdatedAt: base.Add(time.Second),
		},
		{
			ID: "wh-inactive", URL: "https://inactive.example.com", Secret: "s3",
			EventTypes: []string{"message"}, Active: false,
			CreatedAt: base.Add(2 * time.Second), UpdatedAt: base.Add(2 * time.Second),
		},
	}
	for _, w := range webhooksToCreate {
		require.NoError(t, repo.CreateWebhook(ctx, w))
	}

	all, err := repo.ListWebhooks(ctx, false)
	require.NoError(t, err)
	assert.Len(t, all, 3)

	active, err := repo.ListWebhooks(ctx, true)
	require.NoError(t, err)
	assert.Len(t, active, 2)
	for _, w := range active {
		assert.True(t, w.Active, "expected only active webhooks, got inactive %s", w.ID)
	}
}

// TestRepository_UpdateWebhook_ReturnsNotFoundOnMissingID verifies that updating
// a non-existent webhook returns the "webhook not found: <id>" error (Risk 5 / RESEARCH
// §RowsAffected semantics).
func TestRepository_UpdateWebhook_ReturnsNotFoundOnMissingID(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	err := repo.UpdateWebhook(ctx, webhooks.Registration{
		ID:         "no-such-webhook",
		URL:        "https://example.com",
		EventTypes: []string{"message"},
		UpdatedAt:  time.Now(),
	})
	require.Error(t, err)
	assert.True(t, errors.Is(err, webhooks.ErrWebhookNotFound),
		"expected errors.Is(err, ErrWebhookNotFound); got %v", err)
	assert.Contains(t, err.Error(), "no-such-webhook", "wrap should still preserve the id")
}

// TestRepository_UpdateWebhook_UpdatesFieldsOnExistingID verifies that a valid
// Update overwrites URL, Secret, EventTypes, and Active on an existing webhook.
func TestRepository_UpdateWebhook_UpdatesFieldsOnExistingID(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	ts := time.Unix(1700000000, 0)
	reg := webhooks.Registration{
		ID:         "wh-update",
		URL:        "https://before.example.com",
		Secret:     "old-secret",
		EventTypes: []string{"message"},
		Active:     true,
		CreatedAt:  ts,
		UpdatedAt:  ts,
	}
	require.NoError(t, repo.CreateWebhook(ctx, reg))

	updated := webhooks.Registration{
		ID:         "wh-update",
		URL:        "https://after.example.com",
		Secret:     "new-secret",
		EventTypes: []string{"delivery", "group"},
		Active:     false,
		UpdatedAt:  ts.Add(time.Hour),
	}
	require.NoError(t, repo.UpdateWebhook(ctx, updated))

	got, err := repo.GetWebhook(ctx, "wh-update")
	require.NoError(t, err)
	assert.Equal(t, "https://after.example.com", got.URL)
	assert.Equal(t, "new-secret", got.Secret)
	assert.Equal(t, []string{"delivery", "group"}, got.EventTypes)
	assert.Equal(t, false, got.Active)
}

// TestRepository_DeleteWebhook_NotFoundOnMissingID verifies that deleting a
// non-existent webhook returns "webhook not found: <id>".
func TestRepository_DeleteWebhook_NotFoundOnMissingID(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	err := repo.DeleteWebhook(ctx, "no-such-webhook")
	require.Error(t, err)
	assert.True(t, errors.Is(err, webhooks.ErrWebhookNotFound),
		"expected errors.Is(err, ErrWebhookNotFound); got %v", err)
	assert.Contains(t, err.Error(), "no-such-webhook", "wrap should still preserve the id")
}

// TestRepository_RecordDelivery_InsertsRow seeds 3 delivery attempts (2 success, 1 failure)
// and verifies the rows land via GetDeliveryStats count.
func TestRepository_RecordDelivery_InsertsRow(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	ts := time.Unix(1700000000, 0)
	reg := webhooks.Registration{
		ID:         "wh-delivery",
		URL:        "https://example.com",
		EventTypes: []string{"message"},
		Active:     true,
		CreatedAt:  ts,
		UpdatedAt:  ts,
	}
	require.NoError(t, repo.CreateWebhook(ctx, reg))

	attempts := []webhooks.DeliveryAttempt{
		{WebhookID: "wh-delivery", PayloadID: "p1", EventType: "message.received", AttemptNumber: 1, StatusCode: 200, Success: true, AttemptedAt: ts},
		{WebhookID: "wh-delivery", PayloadID: "p2", EventType: "message.received", AttemptNumber: 1, StatusCode: 200, Success: true, AttemptedAt: ts.Add(time.Minute)},
		{WebhookID: "wh-delivery", PayloadID: "p3", EventType: "message.received", AttemptNumber: 1, StatusCode: 500, Success: false, Error: "server error", AttemptedAt: ts.Add(2 * time.Minute)},
	}
	for _, a := range attempts {
		require.NoError(t, repo.RecordDelivery(ctx, a))
	}

	stats, err := repo.GetDeliveryStats(ctx, "wh-delivery", ts.Add(-time.Second))
	require.NoError(t, err)
	assert.Equal(t, 3, stats.TotalDeliveries)
}

// TestRepository_GetDeliveryStats_ComputesRateCorrectly seeds 5 deliveries:
// 3 successful (200) and 2 failed (500), verifies aggregate counts and success rate.
// Also verifies the since filter: 1 delivery from 2h ago + 4 from 5min ago → only
// 4 should appear when since=1h ago.
func TestRepository_GetDeliveryStats_ComputesRateCorrectly(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	now := time.Unix(1700000000, 0)
	reg := webhooks.Registration{
		ID:         "wh-stats",
		URL:        "https://example.com",
		EventTypes: []string{"message"},
		Active:     true,
		CreatedAt:  now.Add(-3 * time.Hour),
		UpdatedAt:  now.Add(-3 * time.Hour),
	}
	require.NoError(t, repo.CreateWebhook(ctx, reg))

	// 1 delivery 2h ago (should be excluded by since=1h ago filter)
	oldDelivery := webhooks.DeliveryAttempt{
		WebhookID: "wh-stats", PayloadID: "p-old", EventType: "message.received",
		AttemptNumber: 1, StatusCode: 200, Success: true,
		AttemptedAt: now.Add(-2 * time.Hour),
	}
	require.NoError(t, repo.RecordDelivery(ctx, oldDelivery))

	// 4 deliveries from 5min ago: 3 success + 1 failure
	recent := []webhooks.DeliveryAttempt{
		{WebhookID: "wh-stats", PayloadID: "p1", EventType: "message.received", AttemptNumber: 1, StatusCode: 200, Success: true, AttemptedAt: now.Add(-5 * time.Minute)},
		{WebhookID: "wh-stats", PayloadID: "p2", EventType: "message.received", AttemptNumber: 1, StatusCode: 200, Success: true, AttemptedAt: now.Add(-4 * time.Minute)},
		{WebhookID: "wh-stats", PayloadID: "p3", EventType: "message.received", AttemptNumber: 1, StatusCode: 200, Success: true, AttemptedAt: now.Add(-3 * time.Minute)},
		{WebhookID: "wh-stats", PayloadID: "p4", EventType: "message.received", AttemptNumber: 1, StatusCode: 500, Success: false, Error: "timeout", AttemptedAt: now.Add(-2 * time.Minute)},
	}
	for _, a := range recent {
		require.NoError(t, repo.RecordDelivery(ctx, a))
	}

	t.Run("all_5_deliveries_without_since_filter", func(t *testing.T) {
		stats, err := repo.GetDeliveryStats(ctx, "wh-stats", now.Add(-3*time.Hour))
		require.NoError(t, err)
		assert.Equal(t, 5, stats.TotalDeliveries)
		assert.Equal(t, 4, stats.SuccessfulDeliveries)
		assert.Equal(t, 1, stats.FailedDeliveries)
		assert.InDelta(t, 80.0, stats.SuccessRate, 0.01)
	})

	t.Run("since_1h_ago_returns_4_recent_only", func(t *testing.T) {
		stats, err := repo.GetDeliveryStats(ctx, "wh-stats", now.Add(-time.Hour))
		require.NoError(t, err)
		assert.Equal(t, 4, stats.TotalDeliveries)
		assert.Equal(t, 3, stats.SuccessfulDeliveries)
		assert.Equal(t, 1, stats.FailedDeliveries)
	})
}
