// Package whatsapp defines the domain-shaped WhatsApp boundary.
// Non-adapter packages depend on WhatsAppClient — never on the whatsmeow
// library types directly.
package whatsapp

import (
	"encoding/json"
	"fmt"
	"strings"
)

// JID is the domain-shaped WhatsApp identifier.
// Construct via ParseJID; keep the canonical string form in raw so String()
// is trivial. The adapter (whatsapp/adapter/whatsmeow/) is responsible for
// converting to/from types.JID at the whatsmeow boundary.
type JID struct {
	raw string
}

// ParseJID parses "user@server" or "user.agent:device@server" forms.
// Returns error on empty input or missing "@".
func ParseJID(s string) (JID, error) {
	if s == "" {
		return JID{}, fmt.Errorf("whatsapp: empty JID")
	}
	if !strings.Contains(s, "@") {
		return JID{}, fmt.Errorf("whatsapp: JID missing @ separator: %q", s)
	}
	return JID{raw: s}, nil
}

// MustParseJID panics on parse error. Test-fixture use only.
func MustParseJID(s string) JID {
	j, err := ParseJID(s)
	if err != nil {
		panic(err)
	}
	return j
}

// String returns the canonical JID representation.
func (j JID) String() string { return j.raw }

// IsEmpty reports whether j was zero-valued / uninitialized.
func (j JID) IsEmpty() bool { return j.raw == "" }

// IsGroup reports whether the server segment is "g.us".
func (j JID) IsGroup() bool {
	at := strings.LastIndex(j.raw, "@")
	if at < 0 {
		return false
	}
	return j.raw[at+1:] == "g.us"
}

// IsLID reports whether the server segment is "lid".
func (j JID) IsLID() bool {
	at := strings.LastIndex(j.raw, "@")
	if at < 0 {
		return false
	}
	return j.raw[at+1:] == "lid"
}

// Server returns the portion of the JID after "@", or "" if no separator.
func (j JID) Server() string {
	at := strings.LastIndex(j.raw, "@")
	if at < 0 {
		return ""
	}
	return j.raw[at+1:]
}

// MarshalJSON renders JID as its canonical string form. Required so
// domain events containing JID fields (e.g. MessageEdit, ReactionEvent)
// round-trip cleanly through pending_mutations.payload JSON — without
// this, the unexported `raw` field would marshal to an empty object.
func (j JID) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(j.raw)
	if err != nil {
		return nil, fmt.Errorf("whatsapp: JID marshal: %w", err)
	}
	return b, nil
}

// UnmarshalJSON parses a JSON string back into a JID. Rejects JSON
// nulls (leaves j zero) but otherwise delegates to ParseJID so the
// "missing @ separator" and empty-string guards keep firing on bad
// input.
func (j *JID) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("whatsapp: JID unmarshal: %w", err)
	}
	if s == "" {
		*j = JID{}
		return nil
	}
	parsed, err := ParseJID(s)
	if err != nil {
		return err
	}
	*j = parsed
	return nil
}

// WithoutDevice strips the ".agent:device" segment from the user part,
// if present. Domain analog of types.JID.ToNonAD().
// Example: "5551234.0:12@s.whatsapp.net" -> "5551234@s.whatsapp.net".
func (j JID) WithoutDevice() JID {
	at := strings.LastIndex(j.raw, "@")
	if at < 0 {
		return j
	}
	user := j.raw[:at]
	server := j.raw[at:]
	// strip ":device"
	if colon := strings.Index(user, ":"); colon >= 0 {
		user = user[:colon]
	}
	// strip ".agent"
	if dot := strings.Index(user, "."); dot >= 0 {
		user = user[:dot]
	}
	return JID{raw: user + server}
}
