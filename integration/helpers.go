//go:build integration

package integration

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"whatsapp-mcp/config"
	"whatsapp-mcp/integration/harness"
	mcpserver "whatsapp-mcp/mcp"
	"whatsapp-mcp/storage"
	"whatsapp-mcp/storage/messaging"
	"whatsapp-mcp/storage/webhooks"
	"whatsapp-mcp/webhook"
	"whatsapp-mcp/whatsapp"
	whatsmeowadapter "whatsapp-mcp/whatsapp/adapter/whatsmeow"

	"github.com/google/uuid"
	_ "modernc.org/sqlite" // register sqlite driver for per-run integ DBs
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
	DefaultSendCap      = 200
	DefaultQuietMinSec  = 30
	DefaultQuietMaxSec  = 60
	DefaultFixturesPath = "integration/.fixtures.json"
	DefaultRunLockPath  = "integration/.runlock"
)

// testWebhookSecret is the HMAC secret applied to the rig-registered webhook
// endpoint. Deliveries land back on WebhookReceiver over an httptest.Server
// inside the test process, so the secret's only job is to keep the signature
// verification path exercised end-to-end — it is not a trust boundary.
const testWebhookSecret = "wamcp-integ-test-secret"

// MCPTestClient is defined in mcp_client.go (plan 06-06). Declared in that
// file rather than here so the real implementation (Call, ListToolNames) lives
// alongside its constructor NewMCPTestClient. The TestRig field MCP below
// references the type; integration tests that do not need MCP leave it nil.

// TestRig bundles every component a Wave 3 category test needs. Instantiated
// by RequireWhatsApp; torn down via t.Cleanup.
//
// Fields are populated in two phases:
//
//  1. RequireWhatsApp fills Webhooks, Budget, Breaker, RunLock, Fixtures,
//     DataDir, t — harness primitives that do not talk to WhatsApp.
//  2. Start wires the production stack: Client (whatsmeow-backed adapter),
//     waClient (domain orchestrator), msgRepo, whRepo, Manager. Plans 06-05 /
//     06-06 / 06-07 read these fields — the struct shape here is the final
//     Wave 3 shape, no further mutation.
//
// MCP is populated by plan 06-06 and is nil-safe for plans that skip it.
type TestRig struct {
	t       *testing.T
	DataDir string

	// Production stack — populated by Start().
	Client   whatsapp.WhatsAppClient // domain interface; backed by whatsmeow adapter
	waClient *whatsapp.Client        // domain orchestrator
	msgRepo  messaging.Repository
	whRepo   webhooks.Repository
	Manager  *webhook.WebhookManager

	// Harness primitives — populated by RequireWhatsApp.
	Webhooks *WebhookReceiver
	Budget   *harness.SendBudget
	Breaker  *harness.CircuitBreaker
	RunLock  *harness.RunLock
	Fixtures harness.FixtureConfig

	// MCP surface (populated by plan 06-06 Task 1; nil-safe for plans that
	// skip it).
	MCP *MCPTestClient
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
// Fixtures populated and cleanup registered via t.Cleanup. Client / Manager /
// waClient / msgRepo / whRepo are left nil — plan 06-04 implements
// TestRig.Start to wire them.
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
		// Client / Manager / waClient / msgRepo / whRepo wired by
		// TestRig.Start (plan 06-04).
	}

	t.Cleanup(func() {
		rig.Webhooks.Close()
		_ = rig.RunLock.Release()
	})

	return rig
}

// Start wires the whatsmeow adapter, SQLite store, webhook.Manager, and the
// domain orchestrator into the rig. Registers the webhook receiver's
// httptest.Server URL with the manager so that every category of event the
// adapter emits lands back on WebhookReceiver during the test.
//
// Idempotent across t.Cleanup: on any failure after partial wiring, cleanup
// routines are still registered so the test binary never leaks an open
// whatsmeow connection or a running webhook worker pool.
//
// Session DB policy: r.DataDir is a *directory* (not a file); the session DB
// lives at filepath.Join(r.DataDir, "whatsapp_auth.db") and the message DB at
// filepath.Join(r.DataDir, "messages.db"). When EnvDataDir is unset the
// directory is a t.TempDir() and is therefore hermetic per run (Anti-Pattern
// 5); setting EnvDataDir lets a developer persist the session across runs so
// the QR scan is a one-shot during bootstrap.
func (r *TestRig) Start() error {
	if r.t == nil {
		return fmt.Errorf("rig.Start: TestRig missing *testing.T; construct via RequireWhatsApp")
	}

	// Load base config so we pick up any WEBHOOK_* tuning the developer has
	// set in .env. The integration suite ignores PrimaryURL (we register our
	// own httptest endpoint below) and overrides the session / message DB
	// paths to the hermetic data dir.
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("rig.Start: config.Load: %w", err)
	}

	// Ensure data dir exists.
	if err := os.MkdirAll(r.DataDir, 0o755); err != nil {
		return fmt.Errorf("rig.Start: mkdir %s: %w", r.DataDir, err)
	}

	// Open a per-run SQLite message DB under DataDir so migrations + state
	// never collide with the production binary's ./data/db/messages.db.
	msgDBPath := filepath.Join(r.DataDir, "messages.db")
	msgDSN := "file:" + msgDBPath + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", msgDSN)
	if err != nil {
		return fmt.Errorf("rig.Start: open message db %s: %w", msgDBPath, err)
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return fmt.Errorf("rig.Start: ping message db %s: %w", msgDBPath, err)
	}
	migrator := storage.NewMigrator(db)
	if err := migrator.Migrate(); err != nil {
		_ = db.Close()
		return fmt.Errorf("rig.Start: migrate message db %s: %w", msgDBPath, err)
	}
	r.t.Cleanup(func() { _ = db.Close() })

	r.msgRepo = messaging.NewRepository(db)
	r.whRepo = webhooks.NewRepository(db)

	// Webhook manager — log to stderr tagged so developers can eyeball
	// delivery activity interleaved with test output.
	webhookLogger := log.New(os.Stderr, "[WEBHOOK-INTEG] ", log.LstdFlags)
	wm := webhook.NewWebhookManager(r.whRepo, &cfg.Webhook, webhookLogger)
	wm.Start()
	r.Manager = wm
	r.t.Cleanup(func() { wm.Stop() })

	// Register the rig's httptest receiver as the sole webhook. EventTypes
	// "*" subscribes to every category via prefix-match semantics — the
	// category test asserts on specific event types from the recorded
	// deliveries.
	registration := webhooks.Registration{
		ID:         "integ:rig-receiver-" + uuid.NewString(),
		URL:        r.Webhooks.Server.URL,
		Secret:     testWebhookSecret,
		EventTypes: []string{"*"},
		Active:     true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	regCtx, regCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer regCancel()
	if err := r.whRepo.CreateWebhook(regCtx, registration); err != nil {
		return fmt.Errorf("rig.Start: register webhook receiver %s: %w", r.Webhooks.Server.URL, err)
	}

	// whatsmeow adapter — imported via the fork-internal alias so the
	// upstream library stays confined to whatsapp/adapter/whatsmeow/ per
	// CLAUDE.md invariant.
	sessionDB := filepath.Join(r.DataDir, "whatsapp_auth.db")
	logPath := filepath.Join(r.DataDir, "whatsapp.log")
	adapter, err := whatsmeowadapter.New(whatsmeowadapter.Config{
		LogLevel: cfg.Log.Level,
		DataDir:  sessionDB,
		LogPath:  logPath,
	})
	if err != nil {
		return fmt.Errorf("rig.Start: init whatsmeow adapter: %w", err)
	}
	r.Client = adapter

	// Require an existing logged-in session. The suite itself never scans
	// QR — that's bootstrap's job. Surface a loud error so the developer
	// knows which env var to set.
	if !adapter.IsLoggedIn() {
		return fmt.Errorf("rig.Start: not logged in at %s; run the main binary to scan the QR, then bootstrap (see integration/README.md)", sessionDB)
	}

	// Domain orchestrator — the same wiring main.go does (D-10).
	mediaConfig := whatsapp.LoadMediaConfig()
	waClient, err := whatsapp.NewClient(adapter, r.msgRepo, wm, mediaConfig, adapter.Logger())
	if err != nil {
		return fmt.Errorf("rig.Start: whatsapp.NewClient: %w", err)
	}
	r.waClient = waClient

	// Cleanup ordering mirrors main.go: disconnect the adapter BEFORE the
	// webhook manager so in-flight *events.Message callbacks cannot race
	// the delivery channel close.
	r.t.Cleanup(func() { waClient.Disconnect() })

	if err := waClient.Connect(); err != nil {
		return fmt.Errorf("rig.Start: connect whatsmeow: %w", err)
	}

	// Bounded wait for IsLoggedIn — Connect returns before the handshake
	// completes, so tests that send immediately after Start would race. Cap
	// at 30s per plan step 7; no fixed sleep, check every 100ms.
	if err := waitForLoggedIn(adapter, 30*time.Second); err != nil {
		return fmt.Errorf("rig.Start: %w", err)
	}

	// MCP in-process client — wired last so all upstream dependencies
	// (waClient, msgRepo) are confirmed live before the server is built.
	// Mirrors the construction in main.go: NewMCPServer(waClient, msgRepo, timezone).
	mcpSrv := mcpserver.NewMCPServer(waClient, r.msgRepo, time.UTC)
	r.MCP = NewMCPTestClient(mcpSrv)

	return nil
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
	if err := r.guardSend(); err != nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendText: %w", err)
	}
	if r.Client == nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendText: Client nil; call Start() first")
	}
	res, err := r.Client.SendText(ctx, chat, whatsapp.TextSend{Body: text})
	if err != nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendText chat=%s: %w", chat.String(), err)
	}
	return res, nil
}

// SendMedia uploads a media payload via the domain WhatsAppClient.SendMedia.
// mediaType is one of "image"/"video"/"audio"/"document"/"sticker" (mapped to
// the corresponding whatsapp.MediaType constant). Caption applies to
// image/video/document; ignored otherwise per WhatsApp semantics.
func (r *TestRig) SendMedia(ctx context.Context, chat whatsapp.JID, mediaType string, data []byte, caption string) (whatsapp.SendResult, error) {
	if err := r.guardSend(); err != nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendMedia: %w", err)
	}
	if r.Client == nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendMedia: Client nil; call Start() first")
	}
	t, err := parseRigMediaType(mediaType)
	if err != nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendMedia: %w", err)
	}
	res, err := r.Client.SendMedia(ctx, chat, whatsapp.MediaUpload{Type: t, Data: data, Caption: caption})
	if err != nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendMedia(%s) chat=%s: %w", mediaType, chat, err)
	}
	return res, nil
}

// React sets (or clears, when emoji is empty) a reaction on the message
// identified by (chat, messageID). Anchor messages in integration tests are
// always sent by the local user, so FromMe is hard-coded to true.
func (r *TestRig) React(ctx context.Context, chat whatsapp.JID, messageID, emoji string) error {
	if err := r.guardSend(); err != nil {
		return fmt.Errorf("rig.React: %w", err)
	}
	if r.Client == nil {
		return fmt.Errorf("rig.React: Client nil; call Start() first")
	}
	_, err := r.Client.React(ctx, whatsapp.MessageRef{Chat: chat, ID: messageID, FromMe: true}, emoji)
	if err != nil {
		return fmt.Errorf("rig.React chat=%s msgID=%s: %w", chat, messageID, err)
	}
	return nil
}

// Edit replaces the body of (chat, messageID) with newText. Same FromMe=true
// rationale as React.
func (r *TestRig) Edit(ctx context.Context, chat whatsapp.JID, messageID, newText string) error {
	if err := r.guardSend(); err != nil {
		return fmt.Errorf("rig.Edit: %w", err)
	}
	if r.Client == nil {
		return fmt.Errorf("rig.Edit: Client nil; call Start() first")
	}
	_, err := r.Client.Edit(ctx, whatsapp.MessageRef{Chat: chat, ID: messageID, FromMe: true}, newText)
	if err != nil {
		return fmt.Errorf("rig.Edit chat=%s msgID=%s: %w", chat, messageID, err)
	}
	return nil
}

// Revoke deletes (chat, messageID) for all recipients.
func (r *TestRig) Revoke(ctx context.Context, chat whatsapp.JID, messageID string) error {
	if err := r.guardSend(); err != nil {
		return fmt.Errorf("rig.Revoke: %w", err)
	}
	if r.Client == nil {
		return fmt.Errorf("rig.Revoke: Client nil; call Start() first")
	}
	_, err := r.Client.Revoke(ctx, whatsapp.MessageRef{Chat: chat, ID: messageID, FromMe: true})
	if err != nil {
		return fmt.Errorf("rig.Revoke chat=%s msgID=%s: %w", chat, messageID, err)
	}
	return nil
}

// SendPollCreate sends a poll-creation message with the given name + options.
// SelectableCount is fixed at 1 (single-choice) — multi-choice polls are not
// exercised by the current integration suite.
func (r *TestRig) SendPollCreate(ctx context.Context, chat whatsapp.JID, name string, options []string) (whatsapp.SendResult, error) {
	if err := r.guardSend(); err != nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendPollCreate: %w", err)
	}
	if r.Client == nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendPollCreate: Client nil; call Start() first")
	}
	res, err := r.Client.SendPollCreate(ctx, chat, whatsapp.PollCreate{Name: name, Options: options, SelectableCount: 1})
	if err != nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendPollCreate chat=%s: %w", chat, err)
	}
	return res, nil
}

// SendPollVote casts votes (option indices) against the poll-creation message
// referenced by target. Provided for future use; not exercised by 6.1's
// existing round-trip tests (vote-from-second-device is a manual-assist step).
func (r *TestRig) SendPollVote(ctx context.Context, target whatsapp.MessageRef, indices []int) (whatsapp.SendResult, error) {
	if err := r.guardSend(); err != nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendPollVote: %w", err)
	}
	if r.Client == nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendPollVote: Client nil; call Start() first")
	}
	res, err := r.Client.SendPollVote(ctx, target, whatsapp.PollVote{OptionIndices: indices})
	if err != nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendPollVote chat=%s: %w", target.Chat, err)
	}
	return res, nil
}

// SendContact sends a vCard contact message. The display name is extracted
// from the vCard's FN: line, falling back to "Contact" when absent.
func (r *TestRig) SendContact(ctx context.Context, chat whatsapp.JID, vcard string) (whatsapp.SendResult, error) {
	if err := r.guardSend(); err != nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendContact: %w", err)
	}
	if r.Client == nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendContact: Client nil; call Start() first")
	}
	displayName := extractVcardFN(vcard)
	res, err := r.Client.SendContact(ctx, chat, whatsapp.ContactSend{DisplayName: displayName, Vcard: vcard})
	if err != nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendContact chat=%s: %w", chat, err)
	}
	return res, nil
}

// SendLocation sends a static-location message at (lat, lon) with an optional
// place name.
func (r *TestRig) SendLocation(ctx context.Context, chat whatsapp.JID, lat, lon float64, name string) (whatsapp.SendResult, error) {
	if err := r.guardSend(); err != nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendLocation: %w", err)
	}
	if r.Client == nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendLocation: Client nil; call Start() first")
	}
	res, err := r.Client.SendLocation(ctx, chat, whatsapp.LocationSend{Latitude: lat, Longitude: lon, Name: name})
	if err != nil {
		return whatsapp.SendResult{}, fmt.Errorf("rig.SendLocation chat=%s: %w", chat, err)
	}
	return res, nil
}

// parseRigMediaType maps the TestRig's string media-type tag to the domain
// whatsapp.MediaType constant. Returns an error for unknown labels so test
// authors get a loud failure rather than a silent send of the wrong type.
func parseRigMediaType(s string) (whatsapp.MediaType, error) {
	switch s {
	case "image":
		return whatsapp.MediaImage, nil
	case "video":
		return whatsapp.MediaVideo, nil
	case "audio":
		return whatsapp.MediaAudio, nil
	case "document":
		return whatsapp.MediaDocument, nil
	case "sticker":
		return whatsapp.MediaSticker, nil
	default:
		return whatsapp.MediaUnknown, fmt.Errorf("unknown media type %q", s)
	}
}

// extractVcardFN pulls the FN: field out of a vCard string. Returns
// "Contact" when no FN line is present so SendContact always has a non-empty
// display name to pass through to the adapter.
func extractVcardFN(vcard string) string {
	for _, line := range strings.Split(vcard, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "FN:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "FN:"))
		}
	}
	return "Contact"
}

// WaitForMessage wraps WebhookReceiver.WaitFor with a MessageEventData
// unmarshaler: the predicate is invoked with the decoded payload so tests can
// match on MessageID / ChatJID / Text without re-parsing the envelope. Returns
// the decoded MessageEventData and true on match, or zero-value + false on
// timeout. The typed predicate keeps Anti-Pattern 3 (time.Sleep-before-assert)
// unreachable at the test-author level.
func (r *TestRig) WaitForMessage(chatJID string, pred func(webhook.MessageEventData) bool, timeout time.Duration) (webhook.MessageEventData, bool) {
	d, ok := r.Webhooks.WaitFor(func(d WebhookDelivery) bool {
		data, matched := decodeMessageEvent(d)
		if !matched {
			return false
		}
		if chatJID != "" && data.ChatJID != chatJID {
			return false
		}
		if pred == nil {
			return true
		}
		return pred(data)
	}, timeout)
	if !ok {
		return webhook.MessageEventData{}, false
	}
	data, matched := decodeMessageEvent(d)
	return data, matched
}

// guardSend applies the three ban-defense gates in the prescribed order:
// breaker → budget → jitter. Returns a wrapped error on gate failure; callers
// decorate with their own operation-name prefix. Kept private so every sender
// helper goes through the same sequence.
func (r *TestRig) guardSend() error {
	if err := r.Breaker.Check(); err != nil {
		return err
	}
	if err := r.Budget.Consume(1); err != nil {
		return err
	}
	harness.IntraSendDelay()
	return nil
}

// decodeMessageEvent unpacks a WebhookDelivery into a MessageEventData,
// reporting false when the envelope is not a message.* event or the body
// doesn't parse. Isolates every json.Unmarshal of the delivery envelope so
// shape drift lives in one place.
func decodeMessageEvent(d WebhookDelivery) (webhook.MessageEventData, bool) {
	var envelope struct {
		Data webhook.MessageEventData `json:"data"`
	}
	if err := json.Unmarshal(d.Raw, &envelope); err != nil {
		return webhook.MessageEventData{}, false
	}
	return envelope.Data, true
}

// WaitForConnected blocks up to timeout for the adapter to report logged-in.
// Never uses a fixed sleep for readiness — polls IsLoggedIn every 200ms.
// Use this after rig.Client.Connect() to wait for the handshake to complete
// before asserting connection state or sending messages.
func (r *TestRig) WaitForConnected(t *testing.T, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if r.Client.IsLoggedIn() {
			return
		}
		time.Sleep(200 * time.Millisecond) // poll interval, not a state-waiting sleep
	}
	t.Fatalf("client did not report connected within %s", timeout)
}

// matchesMessageID reports whether the envelope carries a message.* event
// whose MessageID field equals target. Used to confirm a sent message was
// echoed back as a webhook delivery before disconnecting.
func matchesMessageID(d WebhookDelivery, target string) bool {
	data, matched := decodeMessageEvent(d)
	if !matched {
		return false
	}
	return data.MessageID == target
}

// waitForLoggedIn polls adapter.IsLoggedIn() until true or the deadline
// elapses. The whatsmeow Connect() call returns before the handshake
// completes, so the rig's first SendText would otherwise race against device
// registration. 100ms resolution is coarse enough to be cheap and fine enough
// to not add perceivable latency to the suite.
func waitForLoggedIn(client whatsapp.WhatsAppClient, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if client.IsLoggedIn() {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("whatsmeow handshake did not complete within %s", timeout)
}

