package whatsapp

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"whatsapp-mcp/storage/messaging"

	"github.com/stretchr/testify/require"
)

// TestHistoryDownloadPool_RespectsPoolSize verifies D-17 (bounded worker
// pool). Before the fix, the history-sync download loop at
// whatsapp/handlers.go:741-782 spawned one goroutine per pending download
// (unbounded). After the fix, concurrency is capped at
// MediaConfig.HistoryDownloadWorkers (default 5, env-overridable).
//
// The helper under test (downloadWithPool) is deliberately logger-free —
// keeping the whatsmeow `waLog.Logger` interface out of the test surface per
// CLAUDE.md §WhatsApp library isolation.
//
// Nyquist: asserts the invariant directly via atomic high-water mark, so the
// race detector also observes shared-memory semantics on the semaphore.
func TestHistoryDownloadPool_RespectsPoolSize(t *testing.T) {
	const (
		numDownloads = 100
		workers      = 5
	)

	var (
		active    atomic.Int32
		maxActive atomic.Int32
		callCount atomic.Int32
	)

	fakeDownload := func(ctx context.Context, meta *messaging.MediaMetadata) error {
		callCount.Add(1)
		n := active.Add(1)
		defer active.Add(-1)

		// Update the high-water mark via compare-and-swap.
		for {
			cur := maxActive.Load()
			if n <= cur {
				break
			}
			if maxActive.CompareAndSwap(cur, n) {
				break
			}
		}

		select {
		case <-time.After(50 * time.Millisecond):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	downloads := make([]*messaging.MediaMetadata, numDownloads)
	for i := 0; i < numDownloads; i++ {
		downloads[i] = &messaging.MediaMetadata{
			MessageID: fmt.Sprintf("test-msg-%d", i),
		}
	}

	succeeded, failed := downloadWithPool(context.Background(), downloads, workers, fakeDownload)

	require.Equal(t, int32(numDownloads), callCount.Load(),
		"every download invoked exactly once")
	require.Equal(t, numDownloads, succeeded, "all fake downloads should succeed")
	require.Equal(t, 0, failed, "no fake downloads should fail")

	// BEFORE semaphore bound (Task 3a state): observed value ~numDownloads.
	// AFTER semaphore bound (Task 3b state): <= workers.
	require.LessOrEqual(t, maxActive.Load(), int32(workers),
		"concurrency exceeded pool size: %d > %d", maxActive.Load(), workers)
}
