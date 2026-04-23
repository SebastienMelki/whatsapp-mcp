package harness

import (
	"encoding/json"
	"fmt"
	"os"
)

// FixtureConfig is the on-disk shape of integration/.fixtures.json seeded
// by integration/cmd/bootstrap (D-04). The file is gitignored — it carries
// developer-specific JIDs and must never be committed.
type FixtureConfig struct {
	PrimaryJID    string `json:"primary_jid"`
	SecondJID     string `json:"second_jid"`
	TestGroupJID  string `json:"test_group_jid"`
	TestLabelID   string `json:"test_label_id"`
	SeedMessageID string `json:"seed_message_id"`
	CreatedAt     string `json:"created_at"`
}

// LoadFixtures reads a FixtureConfig from the given path, returning a
// wrapped error distinguishing read failures from parse failures.
func LoadFixtures(path string) (FixtureConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return FixtureConfig{}, fmt.Errorf("load fixtures from %s: %w", path, err)
	}
	var fc FixtureConfig
	if err := json.Unmarshal(data, &fc); err != nil {
		return FixtureConfig{}, fmt.Errorf("parse fixtures: %w", err)
	}
	return fc, nil
}

// SaveFixtures writes fc to path as pretty-printed JSON with mode 0o600.
func SaveFixtures(path string, fc FixtureConfig) error {
	data, err := json.MarshalIndent(fc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode fixtures: %w", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write fixtures to %s: %w", path, err)
	}
	return nil
}
