package whatsapp

import (
	"context"
	"time"
)

// Test-only re-exports for the external whatsapp_test package.
//
// This file is only compiled under `go test`, keeping the production
// whatsapp package free of exported test hooks while letting external
// tests (package whatsapp_test) exercise otherwise-unexported helpers
// without loosening their access for production callers.
var DownloadWithPool = downloadWithPool

// RunPendingMutationsSweep exposes the internal sweep method to
// whatsapp_test so tests can exercise the TTL-sweep pathway without
// racing a goroutine ticker (MSG-13 / D-02 bullet 3).
func (c *Client) RunPendingMutationsSweep(ctx context.Context, now time.Time) {
	c.runPendingMutationsSweep(ctx, now)
}

// SetPendingMutationsTiming overrides the TTL and sweep interval fields on
// Client for tests that drive the goroutine pathway. Must be called before
// Connect(); after Connect() the sweep goroutine reads the field once and
// further mutations have no effect.
func (c *Client) SetPendingMutationsTiming(ttl, interval time.Duration) {
	c.pendingMutationsTTL = ttl
	c.pendingMutationsSweepInterval = interval
}
