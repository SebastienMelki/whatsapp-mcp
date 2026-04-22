package webhook

import (
	"os"
	"testing"
)

// TestMain configures a webhook-package-wide default that permits loopback
// HTTP targets during tests. The delivery-time SSRF blocklist introduced in
// plan 04-05 refuses to dial 127.0.0.1 by default, which would break every
// pre-existing webhook test that points at httptest.NewServer (loopback-only).
//
// Individual tests that exercise the SSRF blocklist itself (see
// delivery_ssrf_test.go, transport_test.go) re-assert the production default
// locally via t.Setenv / by calling newSafeHTTPClient with allowPrivate=false,
// so this package-wide default does not weaken those assertions.
func TestMain(m *testing.M) {
	// Setenv (not t.Setenv — this runs outside a *testing.T) so the flag is
	// active for every test in this package.
	if err := os.Setenv("WAMCP_WEBHOOK_ALLOW_PRIVATE_TARGETS", "true"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}
