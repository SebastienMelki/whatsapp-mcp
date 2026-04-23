package harness

import (
	"math/rand/v2"
	"time"
)

// IntraSendBaseDelay is the hard-coded 500ms floor between consecutive sends
// mandated by INTEG-03. Exported so tests and README can cite the same
// constant without drift.
const IntraSendBaseDelay = 500 * time.Millisecond

// intraSendJitterMax is the upper bound on random jitter added on top of
// IntraSendBaseDelay.
const intraSendJitterMax = 250 * time.Millisecond

// IntraSendDelay blocks the current goroutine for at least IntraSendBaseDelay
// plus up to intraSendJitterMax of random jitter (INTEG-03).
func IntraSendDelay() {
	jitter := time.Duration(rand.Int64N(int64(intraSendJitterMax)))
	time.Sleep(IntraSendBaseDelay + jitter)
}

// QuietPeriod blocks for a randomized minSec..maxSec seconds between test
// clusters (D-03 #4). If maxSec <= minSec the sleep is exactly minSec seconds.
func QuietPeriod(minSec, maxSec int) {
	delta := maxSec - minSec
	n := minSec
	if delta > 0 {
		n += rand.IntN(delta + 1)
	}
	time.Sleep(time.Duration(n) * time.Second)
}
