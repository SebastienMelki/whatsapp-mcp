package harness

import (
	"bytes"
	"regexp"
)

// Normalize redacts volatile fields from a JSON-shaped byte payload so
// integration goldens stay byte-stable across developers and test runs.
//
// The five redaction classes are:
//
//   - <TS>     timestamp / edited_at / ban_expires / created_at
//   - <MSG_ID> message_id / target_message_id / id / quoted_message_id
//   - <JID>    sender_jid / chat_jid / jid / from / to (any WhatsApp JID
//              suffix: @s.whatsapp.net, @g.us, @lid, @broadcast)
//   - <NONCE>  nonce / event_id / correlation_id (hex-ish ids, 20+ chars)
//   - <SIG>    HMAC hex after the literal "v1=" prefix (64 hex chars)
//
// Fixture JIDs (PrimaryJID, SecondJID, TestGroupJID in FixtureConfig) are
// pre-substituted with FIXTURE_* sentinels BEFORE the generic JID regex
// runs — otherwise the developer's phone number could leak past the regex
// via alternate JSON keys. After the generic pass the sentinels are
// canonicalized back to the generic <JID> token so goldens are uniform
// across contributors (RESEARCH Pitfall 2).
//
// The rule set lives in a package-level var so consumers can read the
// regex shapes for doc generation without running normalization.
var rules = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`"(timestamp|edited_at|ban_expires|created_at)":\s*"[^"]+"`), `"$1":"<TS>"`},
	{regexp.MustCompile(`"(message_id|target_message_id|id|quoted_message_id)":\s*"[^"]+"`), `"$1":"<MSG_ID>"`},
	{regexp.MustCompile(`"(sender_jid|chat_jid|jid|from|to)":\s*"[^"]+@(?:s\.whatsapp\.net|g\.us|lid|broadcast)"`), `"$1":"<JID>"`},
	{regexp.MustCompile(`"(nonce|event_id|correlation_id)":\s*"[0-9a-f-]{20,}"`), `"$1":"<NONCE>"`},
	{regexp.MustCompile(`v1=[0-9a-f]{64}`), `v1=<SIG>`},
}

// Normalize applies the redaction rules above, with FixtureConfig JIDs
// pre-substituted then canonicalized to the generic <JID> token.
func Normalize(raw []byte, fx FixtureConfig) []byte {
	out := raw
	if fx.PrimaryJID != "" {
		out = bytes.ReplaceAll(out, []byte(fx.PrimaryJID), []byte("<FIXTURE_PRIMARY>"))
	}
	if fx.SecondJID != "" {
		out = bytes.ReplaceAll(out, []byte(fx.SecondJID), []byte("<FIXTURE_SECOND>"))
	}
	if fx.TestGroupJID != "" {
		out = bytes.ReplaceAll(out, []byte(fx.TestGroupJID), []byte("<FIXTURE_GROUP>"))
	}
	for _, r := range rules {
		out = r.re.ReplaceAll(out, []byte(r.repl))
	}
	// Canonicalize fixture tokens to the generic <JID> token so goldens
	// are stable across developers (Pitfall 2 — no leaked phone numbers).
	out = bytes.ReplaceAll(out, []byte("<FIXTURE_PRIMARY>"), []byte("<JID>"))
	out = bytes.ReplaceAll(out, []byte("<FIXTURE_SECOND>"), []byte("<JID>"))
	out = bytes.ReplaceAll(out, []byte("<FIXTURE_GROUP>"), []byte("<JID>"))
	return out
}
