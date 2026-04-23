package harness

import (
	"errors"
	"fmt"
	"sync"
)

// ErrTripped is wrapped by CircuitBreaker.Check when the breaker has been
// tripped. Callers use errors.Is to detect the condition.
var ErrTripped = errors.New("circuit breaker tripped (ban/block/auth-fail)")

// CircuitBreaker is a one-shot flag tripped by fatal ban / block / auth-fail
// signals delivered through the integration webhook receiver (D-03 #2).
// Once tripped it stays tripped; the first reason wins so a cascade of
// follow-on events does not mask the root cause.
//
// The zero value is ready to use.
type CircuitBreaker struct {
	mu      sync.RWMutex
	tripped bool
	reason  string
}

// Trip marks the breaker as tripped with the given reason. Subsequent
// Trip calls are no-ops — first reason wins.
func (c *CircuitBreaker) Trip(reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.tripped {
		c.tripped = true
		c.reason = reason
	}
}

// Check returns nil if the breaker is intact, or a wrapped ErrTripped carrying
// the first trip reason if it is tripped.
func (c *CircuitBreaker) Check() error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.tripped {
		return fmt.Errorf("%w: %s", ErrTripped, c.reason)
	}
	return nil
}
