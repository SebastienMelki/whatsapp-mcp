package harness

import (
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSendBudget_Consume(t *testing.T) {
	tests := []struct {
		name       string
		cap        int
		calls      []int
		wantErrAt  int // index (0-based) in calls where err first expected; -1 == no error
		wantErrMsg string
	}{
		{"under cap ok", 3, []int{1, 1}, -1, ""},
		{"exactly at cap ok", 3, []int{1, 1, 1}, -1, ""},
		{"over cap errors", 3, []int{1, 1, 1, 1}, 3, "send budget exceeded: cap=3 used=4"},
		{"single large overage", 2, []int{3}, 0, "send budget exceeded: cap=2 used=3"},
		{"sticks tripped", 1, []int{1, 1, 1}, 1, "send budget exceeded: cap=1 used=2"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := NewSendBudget(tc.cap)
			for i, n := range tc.calls {
				err := b.Consume(n)
				if tc.wantErrAt >= 0 && i >= tc.wantErrAt {
					require.Error(t, err, "call %d", i)
					if i == tc.wantErrAt {
						assert.Contains(t, err.Error(), tc.wantErrMsg)
					}
				} else {
					require.NoError(t, err, "call %d", i)
				}
			}
		})
	}
}

func TestSendBudget_ConcurrentConsume(t *testing.T) {
	// Race-check: many goroutines hammer Consume(1) — total successes must
	// equal the cap, overages must error, no data race.
	const cap = 100
	const goroutines = 200
	b := NewSendBudget(cap)
	var wg sync.WaitGroup
	var successes int64
	var mu sync.Mutex
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := b.Consume(1); err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			} else {
				assert.True(t, strings.Contains(err.Error(), "send budget exceeded"))
			}
		}()
	}
	wg.Wait()
	// Because Consume does atomic-add-then-compare without rollback, the
	// "success count" is exactly cap.
	assert.EqualValues(t, cap, successes)
}
