package harness

import (
	"fmt"
	"sync/atomic"
)

// SendBudget enforces a hard ceiling on total sends per go-test invocation
// (D-03 #1). It is a tripwire, not a reservation: Consume atomically increments
// the used counter and then checks the cap. Overages are not rolled back —
// the counter reflects every attempted send so subsequent calls also error.
//
// The zero value is unusable; construct via NewSendBudget.
type SendBudget struct {
	cap  int64
	used int64 // atomic
}

// NewSendBudget returns a SendBudget with the given hard cap.
func NewSendBudget(cap int) *SendBudget {
	return &SendBudget{cap: int64(cap)}
}

// Consume adds n to the used count and returns an error if the cap is
// exceeded. Callers must invoke Consume BEFORE dispatching a send — the
// budget bounds attempted network behavior, not recorded sends.
func (b *SendBudget) Consume(n int) error {
	used := atomic.AddInt64(&b.used, int64(n))
	if used > b.cap {
		return fmt.Errorf("send budget exceeded: cap=%d used=%d", b.cap, used)
	}
	return nil
}
