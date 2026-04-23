package harness

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestIntraSendDelay_SleepsAtLeast500ms(t *testing.T) {
	// Run a few iterations so jitter doesn't render the test deterministic
	// only on the lower bound.
	for i := 0; i < 3; i++ {
		start := time.Now()
		IntraSendDelay()
		elapsed := time.Since(start)
		assert.GreaterOrEqual(t, elapsed, IntraSendBaseDelay,
			"IntraSendDelay must sleep >= 500ms")
		// Upper bound: base (500ms) + up to 250ms jitter + 3x headroom for CI.
		assert.LessOrEqual(t, elapsed, 3*(IntraSendBaseDelay+250*time.Millisecond),
			"IntraSendDelay exceeded generous upper bound")
	}
}

func TestQuietPeriod(t *testing.T) {
	tests := []struct {
		name    string
		minSec  int
		maxSec  int
		wantMin time.Duration
		wantMax time.Duration
	}{
		{"1 to 2 seconds", 1, 2, 1 * time.Second, 3 * time.Second},
		{"min equals max", 1, 1, 1 * time.Second, 3 * time.Second},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Now()
			QuietPeriod(tc.minSec, tc.maxSec)
			elapsed := time.Since(start)
			assert.GreaterOrEqual(t, elapsed, tc.wantMin,
				"QuietPeriod sleep too short")
			assert.LessOrEqual(t, elapsed, tc.wantMax,
				"QuietPeriod sleep too long (3x headroom)")
		})
	}
}

func TestIntraSendBaseDelay_Constant(t *testing.T) {
	// INTEG-03 mandates a 500ms floor; pin this so README + tests cite the
	// same constant.
	assert.Equal(t, 500*time.Millisecond, IntraSendBaseDelay)
}
