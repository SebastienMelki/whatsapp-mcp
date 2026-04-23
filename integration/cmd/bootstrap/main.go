//go:build integration

// Bootstrap seeds integration-test fixtures on the developer's logged-in
// WhatsApp test account and writes integration/.fixtures.json.
//
// Commands:
//
//	seed    - Create seed chats + test group + label; write .fixtures.json
//	status  - Verify fixtures file is present and JIDs still resolve
//	reset   - Delete .fixtures.json (force re-seed on next run)
//
// Example:
//
//	export WAMCP_INTEG_SECOND_JID=5511888888888@s.whatsapp.net
//	go run -tags integration ./integration/cmd/bootstrap seed
//
// The integration suite reads the emitted .fixtures.json via
// harness.LoadFixtures; the file is gitignored. Bootstrap is idempotent: if
// the file exists and all JIDs parse, the seed command prints a confirmation
// and exits 0 (D-04 allows manual fill-in via stdin fallback when the
// WhatsAppClient interface does not yet expose CreateGroup / CreateLabel —
// those are expected to land in later plans).
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"whatsapp-mcp/integration/harness"
	"whatsapp-mcp/paths"
	"whatsapp-mcp/whatsapp"
	whatsmeowadapter "whatsapp-mcp/whatsapp/adapter/whatsmeow"
)

// Env var names duplicated here (rather than importing package integration)
// because package integration is build-tagged integration and bootstrap runs
// as main — cross-import would require the integration package to export its
// constants un-tagged. Keep this table in sync with integration/helpers.go.
const (
	envSecondJID    = "WAMCP_INTEG_SECOND_JID"
	envFixturesPath = "WAMCP_INTEG_FIXTURES_PATH"
	envDataDir      = "WAMCP_INTEG_DATA_DIR"
	envLogLevel     = "LOG_LEVEL"

	defaultFixturesPath = "integration/.fixtures.json"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "seed":
		if err := seed(); err != nil {
			fmt.Printf("Error: %v\n", err)
			os.Exit(1)
		}
	case "status":
		if err := status(); err != nil {
			fmt.Printf("Error: %v\n", err)
			os.Exit(1)
		}
	case "reset":
		if err := reset(); err != nil {
			fmt.Printf("Error: %v\n", err)
			os.Exit(1)
		}
	default:
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println("Bootstrap CLI — seed integration-test fixtures")
	fmt.Println("")
	fmt.Println("Usage:")
	fmt.Println("  go run -tags integration ./integration/cmd/bootstrap <command>")
	fmt.Println("")
	fmt.Println("Commands:")
	fmt.Println("  seed    Seed fixtures on the logged-in account and write .fixtures.json")
	fmt.Println("  status  Show the current fixtures file contents")
	fmt.Println("  reset   Delete the fixtures file (force re-seed on next run)")
	fmt.Println("")
	fmt.Println("Required environment:")
	fmt.Println("  WAMCP_INTEG_SECOND_JID     JID of a second WhatsApp account (e.g. 5511888888888@s.whatsapp.net)")
	fmt.Println("")
	fmt.Println("Optional environment:")
	fmt.Println("  WAMCP_INTEG_FIXTURES_PATH  Override fixtures file path (default: integration/.fixtures.json)")
	fmt.Println("  WAMCP_INTEG_DATA_DIR       Session DB directory (default: paths.WhatsAppAuthDBPath)")
	fmt.Println("")
	fmt.Println("Example:")
	fmt.Println("  export WAMCP_INTEG_SECOND_JID=5511888888888@s.whatsapp.net")
	fmt.Println("  go run -tags integration ./integration/cmd/bootstrap seed")
}

func fixturesPath() string {
	if p := os.Getenv(envFixturesPath); p != "" {
		return p
	}
	return defaultFixturesPath
}

// seed is idempotent (see package doc): existing file with parseable JIDs is
// a no-op; otherwise it connects to WhatsApp, captures PrimaryJID + a seed
// message ID, and prompts for group/label JIDs via stdin per D-04.
func seed() error {
	secondJID := os.Getenv(envSecondJID)
	if secondJID == "" {
		return fmt.Errorf("%s unset; export it before running bootstrap (see integration/README.md)", envSecondJID)
	}

	path := fixturesPath()

	// Idempotency: if the file exists and parses, no-op (D-04, Unknown-8).
	if _, err := os.Stat(path); err == nil {
		fc, loadErr := harness.LoadFixtures(path)
		if loadErr == nil && fc.PrimaryJID != "" && fc.SecondJID != "" && fc.SeedMessageID != "" {
			fmt.Printf("fixtures still valid at %s (primary=%s seed=%s); no-op\n",
				path, fc.PrimaryJID, fc.SeedMessageID)
			return nil
		}
		fmt.Printf("fixtures at %s exist but incomplete; re-seeding (err=%v)\n", path, loadErr)
	}

	// Wire the real whatsmeow adapter using the same config path as main.go
	// (Pattern §Bootstrap). Session DB lives under paths.WhatsAppAuthDBPath
	// unless WAMCP_INTEG_DATA_DIR overrides.
	if err := paths.EnsureDataDirectories(); err != nil {
		return fmt.Errorf("ensure data dirs: %w", err)
	}

	dataDB := paths.WhatsAppAuthDBPath
	if d := os.Getenv(envDataDir); d != "" {
		dataDB = d
	}
	logLevel := os.Getenv(envLogLevel)
	if logLevel == "" {
		logLevel = "WARN"
	}

	adapter, err := whatsmeowadapter.New(whatsmeowadapter.Config{
		LogLevel: logLevel,
		DataDir:  dataDB,
		LogPath:  paths.WhatsAppLogPath,
	})
	if err != nil {
		return fmt.Errorf("init whatsmeow adapter: %w", err)
	}

	var client whatsapp.WhatsAppClient = adapter

	if !client.IsLoggedIn() {
		return errors.New("not logged in; scan QR via the main binary first, then re-run bootstrap")
	}
	if err := client.Connect(); err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer client.Disconnect()

	// Capture PrimaryJID.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	primary, err := client.OwnJID(ctx)
	if err != nil {
		return fmt.Errorf("own jid: %w", err)
	}

	// Parse the second JID to whatsapp.JID. Accepts the raw form written by
	// the user (e.g. 5511888888888@s.whatsapp.net).
	second, err := whatsapp.ParseJID(secondJID)
	if err != nil {
		return fmt.Errorf("parse %s=%q: %w", envSecondJID, secondJID, err)
	}

	// Send the seed message to the second JID. Captured ID is consumed by
	// plan 06-06 for get_reactions / get_receipts / get_poll_votes — it MUST
	// be populated here (action step 10).
	seedText := "WAMCP_INTEG seed " + time.Now().UTC().Format(time.RFC3339)
	res, err := client.SendText(ctx, second, whatsapp.TextSend{Body: seedText})
	if err != nil {
		return fmt.Errorf("send seed message: %w", err)
	}
	fmt.Printf("sent seed message to %s (id=%s)\n", second.String(), res.ID)

	// D-04 fallback: prompt for group + label JIDs via stdin since the
	// WhatsAppClient interface does not yet expose CreateGroup / CreateLabel.
	// A later plan can wire the adapter methods and drop the prompts.
	reader := bufio.NewReader(os.Stdin)
	groupJID, err := prompt(reader, "Create a WhatsApp group named 'WAMCP Integration Test Group' with the second number, then paste its JID")
	if err != nil {
		return err
	}
	labelID, err := prompt(reader, "Create a label named 'WAMCP_TEST' on a chat in WhatsApp, then paste its label ID")
	if err != nil {
		return err
	}

	fc := harness.FixtureConfig{
		PrimaryJID:    primary.String(),
		SecondJID:     second.String(),
		TestGroupJID:  groupJID,
		TestLabelID:   labelID,
		SeedMessageID: res.ID,
		CreatedAt:     time.Now().UTC().Format(time.RFC3339),
	}
	if err := harness.SaveFixtures(path, fc); err != nil {
		return err
	}
	fmt.Printf("seeded fixtures at %s; run `go test -tags integration ./integration/...` to invoke the suite.\n", path)
	return nil
}

// status prints the on-disk fixtures and exits non-zero if missing.
func status() error {
	path := fixturesPath()
	fc, err := harness.LoadFixtures(path)
	if err != nil {
		return fmt.Errorf("load fixtures: %w", err)
	}
	fmt.Printf("path:            %s\n", path)
	fmt.Printf("primary_jid:     %s\n", fc.PrimaryJID)
	fmt.Printf("second_jid:      %s\n", fc.SecondJID)
	fmt.Printf("test_group_jid:  %s\n", fc.TestGroupJID)
	fmt.Printf("test_label_id:   %s\n", fc.TestLabelID)
	fmt.Printf("seed_message_id: %s\n", fc.SeedMessageID)
	fmt.Printf("created_at:      %s\n", fc.CreatedAt)
	return nil
}

// reset removes the fixtures file so the next seed re-runs from scratch.
func reset() error {
	path := fixturesPath()
	if err := os.Remove(path); err != nil {
		if os.IsNotExist(err) {
			fmt.Printf("no fixtures at %s; nothing to do\n", path)
			return nil
		}
		return fmt.Errorf("remove fixtures: %w", err)
	}
	fmt.Printf("removed %s\n", path)
	return nil
}

func prompt(r *bufio.Reader, msg string) (string, error) {
	fmt.Printf("%s: ", msg)
	line, err := r.ReadString('\n')
	if err != nil {
		return "", fmt.Errorf("read stdin: %w", err)
	}
	return strings.TrimSpace(line), nil
}
