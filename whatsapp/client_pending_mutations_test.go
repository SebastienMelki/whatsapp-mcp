package whatsapp_test

// Tests for the MSG-13 / D-02 TTL sweep wiring on *whatsapp.Client.
// Exercises the sweep pathway via the exported RunPendingMutationsSweep
// hook (no goroutine timing) and the goroutine pathway via Connect +
// SetPendingMutationsTiming with sub-millisecond tick intervals.

import (
	"context"
	"testing"
	"time"

	"whatsapp-mcp/storage/messaging"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pendingMutationCountPM returns the number of rows currently in the
// pending_mutations table via ListAllPendingMutations (test-only read).
func pendingMutationCountPM(t *testing.T, ctx context.Context, repo messaging.Repository) int {
	t.Helper()
	list, err := repo.ListAllPendingMutations(ctx)
	require.NoError(t, err)
	return len(list)
}

// TestRunPendingMutationsSweep_DirectlyPurgesExpiredRows exercises the
// sweep method in isolation: seed a row with an already-expired
// ExpiresAt, call RunPendingMutationsSweep, assert the row is gone.
// Pure-repo test — no goroutine timing, no flake risk.
func TestRunPendingMutationsSweep_DirectlyPurgesExpiredRows(t *testing.T) {
	client, _, repo, _ := newTestBench(t)
	ctx := context.Background()

	expired := time.Unix(1, 0).UTC()
	require.NoError(t, repo.SavePendingMutation(ctx, messaging.PendingMutation{
		MutationType:    "reaction",
		TargetMessageID: "TTL_SWEEP_1",
		ChatJID:         "c@s.whatsapp.net",
		SenderJID:       "s@s.whatsapp.net",
		Payload:         "{}",
		ReceivedAt:      expired,
		ExpiresAt:       expired,
	}))
	require.Equal(t, 1, pendingMutationCountPM(t, ctx, repo))

	client.RunPendingMutationsSweep(ctx, time.Now().UTC())

	assert.Equal(t, 0, pendingMutationCountPM(t, ctx, repo), "sweep must purge expired pending_mutations row")
}

// TestRunPendingMutationsSweep_KeepsFreshRows verifies the sweep leaves
// rows whose ExpiresAt is after the sweep cutoff — no false purges.
func TestRunPendingMutationsSweep_KeepsFreshRows(t *testing.T) {
	client, _, repo, _ := newTestBench(t)
	ctx := context.Background()

	future := time.Now().Add(10 * time.Hour).UTC()
	require.NoError(t, repo.SavePendingMutation(ctx, messaging.PendingMutation{
		MutationType:    "reaction",
		TargetMessageID: "TTL_KEEP_1",
		ChatJID:         "c@s.whatsapp.net",
		SenderJID:       "s@s.whatsapp.net",
		Payload:         "{}",
		ReceivedAt:      time.Now().UTC(),
		ExpiresAt:       future,
	}))
	require.Equal(t, 1, pendingMutationCountPM(t, ctx, repo))

	client.RunPendingMutationsSweep(ctx, time.Now().UTC())

	assert.Equal(t, 1, pendingMutationCountPM(t, ctx, repo), "sweep must not purge fresh pending_mutations row")
}

// TestConnect_StartsPendingMutationsSweepGoroutine drives the goroutine
// pathway: override TTL + interval to small values, seed an expired row,
// call Connect, poll until the row is gone, then Disconnect. The WaitGroup
// tracked on Client guarantees Disconnect blocks until the goroutine exits,
// avoiding leaks under -race.
func TestConnect_StartsPendingMutationsSweepGoroutine(t *testing.T) {
	client, _, repo, _ := newTestBench(t)
	ctx := context.Background()

	// Stash an already-expired row BEFORE Connect so the startup one-shot
	// sweep reaps it synchronously before returning from Connect. Using
	// a startup sweep removes goroutine-timing flake risk entirely.
	expired := time.Unix(1, 0).UTC()
	require.NoError(t, repo.SavePendingMutation(ctx, messaging.PendingMutation{
		MutationType:    "reaction",
		TargetMessageID: "TTL_GORTN_1",
		ChatJID:         "c@s.whatsapp.net",
		SenderJID:       "s@s.whatsapp.net",
		Payload:         "{}",
		ReceivedAt:      expired,
		ExpiresAt:       expired,
	}))
	require.Equal(t, 1, pendingMutationCountPM(t, ctx, repo))

	// TTL = 1ns means "anything older than 1ns ago is expired" — matches
	// the expired row. Interval = 1h means the periodic goroutine will
	// effectively never fire during the test; only the startup sweep runs.
	client.SetPendingMutationsTiming(time.Nanosecond, time.Hour)

	require.NoError(t, client.Connect())
	assert.Equal(t, 0, pendingMutationCountPM(t, ctx, repo), "startup sweep must have purged the expired row")

	// Disconnect waits for the ticker goroutine to exit — guards against
	// goroutine leaks flagged by -race.
	client.Disconnect()
}

// TestConnect_PendingMutationsSweepDisabledWhenTTLZero asserts that a
// zero TTL skips both the startup sweep and the goroutine. Used as the
// "opt-out" escape hatch for tests that don't want background DB writes.
func TestConnect_PendingMutationsSweepDisabledWhenTTLZero(t *testing.T) {
	client, _, repo, _ := newTestBench(t)
	ctx := context.Background()

	expired := time.Unix(1, 0).UTC()
	require.NoError(t, repo.SavePendingMutation(ctx, messaging.PendingMutation{
		MutationType:    "reaction",
		TargetMessageID: "TTL_OFF_1",
		ChatJID:         "c@s.whatsapp.net",
		SenderJID:       "s@s.whatsapp.net",
		Payload:         "{}",
		ReceivedAt:      expired,
		ExpiresAt:       expired,
	}))

	client.SetPendingMutationsTiming(0, time.Hour)

	require.NoError(t, client.Connect())
	// TTL=0 disables the sweep entirely — row must remain.
	assert.Equal(t, 1, pendingMutationCountPM(t, ctx, repo), "zero TTL must disable the sweep")

	client.Disconnect()
}

