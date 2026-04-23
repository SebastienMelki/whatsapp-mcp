//go:build integration

package integration

import (
	"testing"
)

// TestRoundTrip_Buttons covers MSG-10 (interactive buttons / list / template).
// None of these are on the domain WhatsAppClient interface today (deferred
// item #1); the table is kept so the gap is visible in test output.
func TestRoundTrip_Buttons(t *testing.T) {
	rig := RequireWhatsApp(t)

	// Call Start so the fixtures + adapter wiring is exercised even though
	// the rows all skip — drives any setup regression loudly.
	if err := rig.Start(); err != nil {
		t.Fatalf("rig.Start: %v", err)
	}

	t.Run("button reply message", func(t *testing.T) {
		t.Skipf("interactive buttons send not on domain interface; deferred item #1")
	})
	t.Run("list-reply", func(t *testing.T) {
		t.Skipf("list-reply send not on domain interface; deferred item #1")
	})
	t.Run("template (if accepted by test account — else skip-with-note)", func(t *testing.T) {
		t.Skipf("template send not on domain interface; deferred item #1")
	})
}
