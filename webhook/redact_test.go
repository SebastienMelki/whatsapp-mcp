package webhook

import (
	"strings"
	"testing"
)

// TestRedactURL covers the full matrix of redaction behaviors: plain URLs pass
// through, userinfo is masked, and any query parameter whose name contains one
// of the sensitive tokens (secret, token, key, password, signature) has its
// value redacted. Case-insensitive. Unparseable input returns a fixed sentinel
// string so operators see the redaction happened rather than a crash.
func TestRedactURL(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		wantExact   string   // when non-empty, expect exact match
		wantContain []string // each substring must appear
		wantMissing []string // each substring must NOT appear
	}{
		{
			name:      "no-op plain URL",
			input:     "https://example.com/hook",
			wantExact: "https://example.com/hook",
		},
		//nolint:gosec // G101: synthetic test fixture exercising the redaction path; not a real secret.
		{
			name:        "userinfo masked",
			input:       "https://alice:supersecret@example.com/hook",
			wantContain: []string{"REDACTED:REDACTED@"},
			wantMissing: []string{"alice", "supersecret"},
		},
		{
			name:        "secret query param",
			input:       "https://example.com?api_secret=abc&other=x",
			wantContain: []string{"api_secret=REDACTED", "other=x"},
			wantMissing: []string{"abc"},
		},
		{
			name:        "token query param",
			input:       "https://example.com?token=xyz",
			wantContain: []string{"token=REDACTED"},
			wantMissing: []string{"xyz"},
		},
		{
			name:        "key query param",
			input:       "https://example.com?apikey=xyz",
			wantContain: []string{"apikey=REDACTED"},
			wantMissing: []string{"xyz"},
		},
		{
			name:        "password query param",
			input:       "https://example.com?password=xyz",
			wantContain: []string{"password=REDACTED"},
			wantMissing: []string{"xyz"},
		},
		{
			name:        "signature query param",
			input:       "https://example.com?signature=xyz",
			wantContain: []string{"signature=REDACTED"},
			wantMissing: []string{"xyz"},
		},
		{
			name:        "case-insensitive",
			input:       "https://example.com?API_SECRET=xyz",
			wantContain: []string{"API_SECRET=REDACTED"},
			wantMissing: []string{"xyz"},
		},
		{
			name:      "unparseable",
			input:     "://bogus",
			wantExact: "[unparseable-url]",
		},
		{
			name:      "empty string",
			input:     "",
			wantExact: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := redactURL(tc.input)
			if tc.wantExact != "" || (tc.wantExact == "" && tc.input == "") {
				if got != tc.wantExact {
					t.Fatalf("redactURL(%q) = %q, want %q", tc.input, got, tc.wantExact)
				}
				return
			}
			for _, sub := range tc.wantContain {
				if !strings.Contains(got, sub) {
					t.Errorf("redactURL(%q) = %q, missing substring %q", tc.input, got, sub)
				}
			}
			for _, sub := range tc.wantMissing {
				if strings.Contains(got, sub) {
					t.Errorf("redactURL(%q) = %q, leaked substring %q", tc.input, got, sub)
				}
			}
		})
	}
}
