package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalize(t *testing.T) {
	fx := FixtureConfig{
		PrimaryJID:   "5511999999999@s.whatsapp.net",
		SecondJID:    "5512888888888@s.whatsapp.net",
		TestGroupJID: "120363111111111111@g.us",
	}

	tests := []struct {
		name       string
		in         string
		want       string
		notContain []string // substrings that MUST NOT appear in output
	}{
		{
			name: "timestamp redaction",
			in:   `{"timestamp":"2026-04-23T12:00:00Z"}`,
			want: `{"timestamp":"<TS>"}`,
		},
		{
			name: "edited_at redaction (same TS class)",
			in:   `{"edited_at":"2026-04-23T12:00:00Z"}`,
			want: `{"edited_at":"<TS>"}`,
		},
		{
			name: "message_id redaction",
			in:   `{"message_id":"3EB0ABCDEF0123456789"}`,
			want: `{"message_id":"<MSG_ID>"}`,
		},
		{
			name: "quoted_message_id redaction (same MSG_ID class)",
			in:   `{"quoted_message_id":"3EB0FOO"}`,
			want: `{"quoted_message_id":"<MSG_ID>"}`,
		},
		{
			name:       "unknown JID (not in fixtures) redacted generically",
			in:         `{"sender_jid":"5599000000000@s.whatsapp.net"}`,
			want:       `{"sender_jid":"<JID>"}`,
			notContain: []string{"5599000000000"},
		},
		{
			name: "group JID redacted",
			in:   `{"chat_jid":"120363999999999999@g.us"}`,
			want: `{"chat_jid":"<JID>"}`,
		},
		{
			name: "nonce (UUIDv4-ish hex) redaction",
			in:   `{"nonce":"a1b2c3d4e5f67890abcd"}`,
			want: `{"nonce":"<NONCE>"}`,
		},
		{
			name: "correlation_id redaction",
			in:   `{"correlation_id":"abcdef0123456789abcdef"}`,
			want: `{"correlation_id":"<NONCE>"}`,
		},
		{
			name: "HMAC sig after v1= redaction",
			in:   `X-Signature: v1=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef`,
			want: `X-Signature: v1=<SIG>`,
		},
		{
			name: "combined payload — all five classes redacted in one pass",
			in: `{"timestamp":"2026-04-23T12:00:00Z","message_id":"3EB0FOO",` +
				`"sender_jid":"5511999999999@s.whatsapp.net",` +
				`"to":"5512888888888@s.whatsapp.net",` +
				`"nonce":"a1b2c3d4e5f67890abcd",` +
				`"sig":"v1=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}`,
			want: `{"timestamp":"<TS>","message_id":"<MSG_ID>",` +
				`"sender_jid":"<JID>",` +
				`"to":"<JID>",` +
				`"nonce":"<NONCE>",` +
				`"sig":"v1=<SIG>"}`,
			notContain: []string{"5511999999999", "5512888888888", "3EB0FOO", "2026-04-23"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Normalize([]byte(tc.in), fx)
			assert.Equal(t, tc.want, string(got))
			for _, nc := range tc.notContain {
				assert.NotContains(t, string(got), nc,
					"%q must not leak into normalized output", nc)
			}
		})
	}
}

// TestNormalize_FixturePrimaryJIDIsRedacted is the regression guard for
// RESEARCH Pitfall 2 — the developer's fixture phone number must not leak
// into committed goldens.
func TestNormalize_FixturePrimaryJIDIsRedacted(t *testing.T) {
	fx := FixtureConfig{
		PrimaryJID:   "5511999999999@s.whatsapp.net",
		SecondJID:    "5512888888888@s.whatsapp.net",
		TestGroupJID: "120363111111111111@g.us",
	}
	in := []byte(`{"sender_jid":"5511999999999@s.whatsapp.net",` +
		`"to":"5512888888888@s.whatsapp.net",` +
		`"chat_jid":"120363111111111111@g.us"}`)
	got := string(Normalize(in, fx))

	// None of the fixture phone numbers may appear in the output.
	assert.NotContains(t, got, "5511999999999")
	assert.NotContains(t, got, "5512888888888")
	assert.NotContains(t, got, "120363111111111111")

	// They must be canonicalized to the generic <JID> token so goldens are
	// stable across developers.
	assert.Equal(t, `{"sender_jid":"<JID>","to":"<JID>","chat_jid":"<JID>"}`, got)

	// And the fixture sentinel tokens themselves must not leak either.
	assert.False(t, strings.Contains(got, "FIXTURE_"),
		"FIXTURE_* sentinels must be canonicalized away")
}

func TestFixtureConfig_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".fixtures.json")

	original := FixtureConfig{
		PrimaryJID:    "5511999999999@s.whatsapp.net",
		SecondJID:     "5512888888888@s.whatsapp.net",
		TestGroupJID:  "120363111111111111@g.us",
		TestLabelID:   "42",
		SeedMessageID: "3EB0ABCDEF",
		CreatedAt:     "2026-04-23T12:00:00Z",
	}

	require.NoError(t, SaveFixtures(path, original))
	loaded, err := LoadFixtures(path)
	require.NoError(t, err)
	assert.Equal(t, original, loaded)
}

func TestLoadFixtures_MissingFileError(t *testing.T) {
	_, err := LoadFixtures(filepath.Join(t.TempDir(), "does-not-exist.json"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "load fixtures")
}

func TestLoadFixtures_MalformedJSONError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	require.NoError(t, os.WriteFile(path, []byte("{not json"), 0o600))
	_, err := LoadFixtures(path)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "parse fixtures")
}
