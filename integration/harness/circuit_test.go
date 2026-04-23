package harness

import (
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCircuitBreaker_Check(t *testing.T) {
	tests := []struct {
		name       string
		trips      []string
		wantErr    bool
		wantReason string
	}{
		{"zero value not tripped", nil, false, ""},
		{"single trip returns ErrTripped", []string{"temp_ban"}, true, "temp_ban"},
		{"first reason wins", []string{"temp_ban", "other"}, true, "temp_ban"},
		{"many trips first wins", []string{"a", "b", "c", "d"}, true, "a"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var c CircuitBreaker
			for _, r := range tc.trips {
				c.Trip(r)
			}
			err := c.Check()
			if !tc.wantErr {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.ErrorIs(t, err, ErrTripped)
			assert.Contains(t, err.Error(), tc.wantReason)
		})
	}
}

func TestCircuitBreaker_ErrTrippedSentinel(t *testing.T) {
	// Ensure ErrTripped is the exported sentinel consumers can errors.Is against.
	var c CircuitBreaker
	c.Trip("temp_ban")
	err := c.Check()
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrTripped))
}

func TestCircuitBreaker_ConcurrentTrip(t *testing.T) {
	// Race-check: many goroutines trip + check; first reason wins, no race.
	var c CircuitBreaker
	var wg sync.WaitGroup
	const n = 50
	for i := 0; i < n; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); c.Trip("race") }()
		go func() { defer wg.Done(); _ = c.Check() }()
	}
	wg.Wait()
	err := c.Check()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "race")
}
