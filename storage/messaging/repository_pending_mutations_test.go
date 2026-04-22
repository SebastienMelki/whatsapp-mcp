package messaging_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"whatsapp-mcp/storage/messaging"
)

// MSG-13 / Phase 5 foundations. Pending mutations is the staging table for
// orphan edits/revokes/reactions/poll-votes whose target message has not
// yet been stored. These tests exercise the full CRUD + TTL sweep contract
// against real in-memory SQLite (CLAUDE.md §Testing).

func newPendingMutation(targetID, mutationType string, received time.Time, ttl time.Duration) messaging.PendingMutation {
	return messaging.PendingMutation{
		MutationType:    mutationType,
		TargetMessageID: targetID,
		ChatJID:         "5511@s.whatsapp.net",
		SenderJID:       "5522@s.whatsapp.net",
		Payload:         `{"kind":"` + mutationType + `"}`,
		ReceivedAt:      received,
		ExpiresAt:       received.Add(ttl),
	}
}

func TestPendingMutation_SaveAndDrainForTarget(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	now := time.Unix(1_700_000_000, 0)
	m := newPendingMutation("msg-A", "reaction", now, 30*24*time.Hour)
	require.NoError(t, repo.SavePendingMutation(ctx, m))

	got, err := repo.DrainPendingMutationsForTarget(ctx, "msg-A")
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "reaction", got[0].MutationType)
	assert.Equal(t, "msg-A", got[0].TargetMessageID)
	assert.Equal(t, "5511@s.whatsapp.net", got[0].ChatJID)
	assert.Equal(t, "5522@s.whatsapp.net", got[0].SenderJID)
	assert.Equal(t, `{"kind":"reaction"}`, got[0].Payload)
	assert.Equal(t, now.Unix(), got[0].ReceivedAt.Unix())
	assert.Equal(t, now.Add(30*24*time.Hour).Unix(), got[0].ExpiresAt.Unix())
	assert.Greater(t, got[0].ID, int64(0))
}

func TestPendingMutation_DrainUnknownTarget_ReturnsEmpty(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	got, err := repo.DrainPendingMutationsForTarget(ctx, "no-such-msg")
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestPendingMutation_ListAll_ReturnsEveryEntry(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	now := time.Unix(1_700_000_000, 0)
	require.NoError(t, repo.SavePendingMutation(ctx, newPendingMutation("msg-A", "edit", now, time.Hour)))
	require.NoError(t, repo.SavePendingMutation(ctx, newPendingMutation("msg-B", "revoke", now.Add(time.Second), time.Hour)))
	require.NoError(t, repo.SavePendingMutation(ctx, newPendingMutation("msg-C", "reaction", now.Add(2*time.Second), time.Hour)))

	got, err := repo.ListAllPendingMutations(ctx)
	require.NoError(t, err)
	require.Len(t, got, 3)

	targets := []string{got[0].TargetMessageID, got[1].TargetMessageID, got[2].TargetMessageID}
	assert.ElementsMatch(t, []string{"msg-A", "msg-B", "msg-C"}, targets)
}

func TestPendingMutation_Delete_RemovesSpecificRow(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	now := time.Unix(1_700_000_000, 0)
	require.NoError(t, repo.SavePendingMutation(ctx, newPendingMutation("msg-A", "edit", now, time.Hour)))
	require.NoError(t, repo.SavePendingMutation(ctx, newPendingMutation("msg-B", "revoke", now, time.Hour)))

	all, err := repo.ListAllPendingMutations(ctx)
	require.NoError(t, err)
	require.Len(t, all, 2)

	// Delete the one with target msg-A.
	var idA int64
	for _, p := range all {
		if p.TargetMessageID == "msg-A" {
			idA = p.ID
		}
	}
	require.NotZero(t, idA, "should have found msg-A row")
	require.NoError(t, repo.DeletePendingMutation(ctx, idA))

	remaining, err := repo.ListAllPendingMutations(ctx)
	require.NoError(t, err)
	require.Len(t, remaining, 1)
	assert.Equal(t, "msg-B", remaining[0].TargetMessageID)
}

func TestPendingMutation_PurgeStale_RemovesExpired(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	base := time.Unix(1_700_000_000, 0)
	// Old: received 48h ago, expired 18h ago.
	old := newPendingMutation("msg-old", "edit", base.Add(-48*time.Hour), 30*time.Hour)
	// Fresh: received 1h ago, expires 29h from now.
	fresh := newPendingMutation("msg-fresh", "revoke", base.Add(-1*time.Hour), 30*time.Hour)

	require.NoError(t, repo.SavePendingMutation(ctx, old))
	require.NoError(t, repo.SavePendingMutation(ctx, fresh))

	// Purge anything that expired before `base`. Old's ExpiresAt is base-18h,
	// so it should be purged; fresh's ExpiresAt is base+29h, so it survives.
	n, err := repo.PurgeStalePendingMutations(ctx, base)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n, "exactly one stale row should be purged")

	remaining, err := repo.ListAllPendingMutations(ctx)
	require.NoError(t, err)
	require.Len(t, remaining, 1)
	assert.Equal(t, "msg-fresh", remaining[0].TargetMessageID)
}

func TestPendingMutation_MutationType_RoundTripAllSupportedValues(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)

	now := time.Unix(1_700_000_000, 0)
	types := []string{"edit", "revoke", "reaction", "poll_vote"}
	for i, mt := range types {
		m := newPendingMutation("msg-"+mt, mt, now.Add(time.Duration(i)*time.Second), time.Hour)
		require.NoError(t, repo.SavePendingMutation(ctx, m))
	}

	for _, mt := range types {
		got, err := repo.DrainPendingMutationsForTarget(ctx, "msg-"+mt)
		require.NoError(t, err)
		require.Len(t, got, 1, "round-trip failed for mutation_type=%s", mt)
		assert.Equal(t, mt, got[0].MutationType)
	}
}
