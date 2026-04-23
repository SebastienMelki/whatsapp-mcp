//go:build integration

package integration

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"whatsapp-mcp/integration/harness"
	"whatsapp-mcp/whatsapp"
)

// Environment variable names for the integration suite. Declared here (not in
// 06-04 or the bootstrap CLI) so every other package that reads or documents
// them — including integration/README.md and integration/cmd/bootstrap —
// imports a single source of truth. See integration/README.md for operator
// documentation and defaults.
const (
	// EnvSecondJID is the required JID of a second WhatsApp account used as
	// the recipient for send-and-observe tests. Unset means skip (D-05).
	EnvSecondJID = "WAMCP_INTEG_SECOND_JID"

	// EnvSendCap is the hard per-run ceiling on total messages sent by the
	// suite. Default: DefaultSendCap.
	EnvSendCap = "WAMCP_INTEG_SEND_CAP"

	// EnvQuietMin / EnvQuietMax bound the random quiet period between test
	// clusters (D-03 #4). Defaults: DefaultQuietMinSec / DefaultQuietMaxSec.
	EnvQuietMin = "WAMCP_INTEG_QUIET_MIN_SEC"
	EnvQuietMax = "WAMCP_INTEG_QUIET_MAX_SEC"

	// EnvFixturesPath overrides the default fixtures file location.
	// Default: DefaultFixturesPath.
	EnvFixturesPath = "WAMCP_INTEG_FIXTURES_PATH"

	// EnvAllowRestart is the escape hatch for the run-lock. Set to "true" to
	// force re-acquisition over a stale marker. Default: false.
	EnvAllowRestart = "WAMCP_INTEG_ALLOW_RESTART"

	// EnvDataDir overrides the hermetic t.TempDir() data directory so
	// bootstrap and suite runs can share the same session DB without
	// re-scanning the QR each invocation. Default: t.TempDir().
	EnvDataDir = "WAMCP_INTEG_DATA_DIR"
)

// Defaults used when the corresponding env var is unset.
const (
	DefaultSendCap       = 200
	DefaultQuietMinSec   = 30
	DefaultQuietMaxSec   = 60
	DefaultFixturesPath  = "integration/.fixtures.json"
	DefaultRunLockPath   = "integration/.runlock"
)

// MCPTestClient is a placeholder for the plan 06-06 MCP-over-stdio client.
// Declared here (not yet implemented) so the TestRig shape is stable across
// waves — Wave 3 tests that do not need MCP can leave rig.MCP nil.
type MCPTestClient struct{}

// TestRig bundles every component a Wave 3 category test needs. Instantiated
// by RequireWhatsApp; torn down via t.Cleanup.
//
// Client and MCP are intentionally left nil by RequireWhatsApp in plan 06-03 —
// the full wiring (whatsmeow adapter + SQLite + webhook.Manager + MCP server)
// lands in plan 06-04 via TestRig.Start. Helpers that send messages must call
// Start first; those that only need the budget / breaker / fixtures can skip
// it.
type TestRig struct {
	Client   whatsapp.WhatsAppClient
	Webhooks *WebhookReceiver
	Budget   *harness.SendBudget
	Breaker  *harness.CircuitBreaker
	RunLock  *harness.RunLock
	Fixtures harness.FixtureConfig
	MCP      *MCPTestClient
	DataDir  string

	t *testing.T
}

// RequireWhatsApp is the canonical skip helper for the integration suite
// (INTEG-02). It enforces three gates in order:
//
//  1. WAMCP_INTEG_SECOND_JID must be set — missing means "not a WhatsApp-enabled
//     machine", so t.Skip (not t.Fatal).
//  2. The fixtures file must exist and parse — missing means "bootstrap not
//     run", so t.Skip with the resolution step.
//  3. The run-lock must be acquirable — a stale lock is an operator error, so
//     t.Fatal. The error text names the WAMCP_INTEG_ALLOW_RESTART escape
//     hatch per RESEARCH Pitfall 3.
//
// On success, returns a TestRig with Budget / Breaker / Webhooks / RunLock /
// Fixtures populated and cleanup registered via t.Cleanup. Client and MCP are
// left nil — plan 06-04 implements TestRig.Start to wire them.
func RequireWhatsApp(t *testing.T) *TestRig {
	t.Helper()

	if os.Getenv(EnvSecondJID) == "" {
		t.Skipf("%s unset; skipping real-WhatsApp integration test (see integration/README.md)", EnvSecondJID)
	}

	fixturesPath := os.Getenv(EnvFixturesPath)
	if fixturesPath == "" {
		fixturesPath = DefaultFixturesPath
	}
	fc, err := harness.LoadFixtures(fixturesPath)
	if err != nil {
		t.Skipf("fixtures not found at %s; run bootstrap (see integration/README.md): %v", fixturesPath, err)
	}

	allowRestart := os.Getenv(EnvAllowRestart) == "true"
	lock, err := harness.Acquire(DefaultRunLockPath, allowRestart)
	if err != nil {
		// Operator error (stale lock). Loud failure, not skip — the message
		// already names the escape hatch env var per Pitfall 3.
		t.Fatalf("acquire run-lock: %v", err)
	}

	sendCap := DefaultSendCap
	if raw := os.Getenv(EnvSendCap); raw != "" {
		n, parseErr := strconv.Atoi(raw)
		if parseErr != nil || n <= 0 {
			_ = lock.Release()
			t.Fatalf("invalid %s=%q: must be a positive integer", EnvSendCap, raw)
		}
		sendCap = n
	}

	dataDir := os.Getenv(EnvDataDir)
	if dataDir == "" {
		dataDir = t.TempDir()
	}

	breaker := &harness.CircuitBreaker{}
	rig := &TestRig{
		Webhooks: NewWebhookReceiver(breaker),
		Budget:   harness.NewSendBudget(sendCap),
		Breaker:  breaker,
		RunLock:  lock,
		Fixtures: fc,
		DataDir:  dataDir,
		t:        t,
		// Client + MCP wired by TestRig.Start (plan 06-04).
	}

	t.Cleanup(func() {
		rig.Webhooks.Close()
		_ = rig.RunLock.Release()
	})

	return rig
}

// Start wires the whatsmeow adapter, SQLite store, webhook.Manager, and MCP
// server into the rig. Wave 3 plan 06-04 implements this; plan 06-03 ships
// the skeleton so the TestRig struct shape is stable.
//
// TODO(Wave 3 plan 06-04): wire whatsmeow adapter + sqlite + webhook manager
// + MCP server here; register rig.Webhooks.Server.URL with the manager.
func (r *TestRig) Start() error {
	return fmt.Errorf("TestRig.Start: not implemented until plan 06-04")
}

// SendText is the rig-mediated send path that every category test must use.
// It enforces the four D-03 ban defenses:
//
//  1. CircuitBreaker.Check — refuse if a previous ban-adjacent event tripped
//     the breaker.
//  2. SendBudget.Consume — refuse if the per-run send cap is exhausted.
//  3. harness.IntraSendDelay — sleep ≥500ms + random jitter (INTEG-03).
//  4. Client.SendText — the actual network call.
//
// Callers wrap failures with correlation-ID context per PATTERNS §Correlation-ID
// Logging so the test log maps back to delivery logs.
func (r *TestRig) SendText(ctx context.Context, chat whatsapp.JID, text string) (whatsapp.SendResult, error) {
	if err := r.Breaker.Check(); err != nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendText: %w", err)
	}
	if err := r.Budget.Consume(1); err != nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendText: %w", err)
	}
	harness.IntraSendDelay()
	if r.Client == nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendText: Client nil; call Start() first (not implemented until plan 06-04)")
	}
	res, err := r.Client.SendText(ctx, chat, text)
	if err != nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendText chat=%s: %w", chat.String(), err)
	}
	return res, nil
}
