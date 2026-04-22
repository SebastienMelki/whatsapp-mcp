package webhook

import "time"

// AccountEventData carries account-scope changes (identity, privacy, blocklist)
// for account.* and blocklist.* events.
//
// JSON tags are stable (additive-only).
type AccountEventData struct {
	JID       string            `json:"jid,omitempty"`
	Timestamp time.Time         `json:"timestamp"`
	EventKind string            `json:"event_kind"`         // "identity_changed"|"privacy_updated"|"blocklist_updated"
	Implicit  bool              `json:"implicit,omitempty"` // identity: implicit vs manual verification
	Changed   map[string]string `json:"changed,omitempty"`  // privacy: changed setting → new value
	// Blocklist changes: list of {jid, action} pairs.
	BlocklistChanges []BlocklistChange `json:"blocklist_changes,omitempty"`
}

// BlocklistChange is one per-JID change in a blocklist update.
type BlocklistChange struct {
	JID    string `json:"jid"`
	Action string `json:"action"` // "block" | "unblock"
}

type AccountIdentityChangedPayload = AccountEventData
type AccountPrivacyUpdatedPayload  = AccountEventData
type BlocklistUpdatedPayload       = AccountEventData
