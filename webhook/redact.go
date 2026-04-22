package webhook

import (
	"net/url"
	"strings"
)

// secretParamSubstrings names query-parameter name fragments whose values must
// be masked before a URL is emitted to logs. Matching is case-insensitive and
// substring-based so variants like "api_secret", "X-Signature",
// "access_token", "apikey", "session_password" all redact correctly.
var secretParamSubstrings = []string{
	"secret",
	"token",
	"key",
	"password",
	"signature",
}

// redactURL returns a loggable form of rawURL with userinfo and any
// secret-named query parameter values replaced by "REDACTED".
//
// Behavior:
//   - Empty input returns empty string (callers that log "url=" for unknown
//     webhooks pass "" and should see "" rather than "[unparseable-url]").
//   - url.Parse failure returns "[unparseable-url]" — a fixed sentinel chosen
//     so operators see redaction occurred rather than a silent pass-through of
//     whatever malformed string was in memory.
//   - Userinfo (user:password@host) is replaced by "REDACTED:REDACTED".
//   - Any query param whose key (lowercased) contains one of the entries in
//     secretParamSubstrings has its value set to "REDACTED".
//
// Kept unexported: this helper is a webhook-package logging concern, not a
// general-purpose utility. Moving it to a shared package would invite misuse
// outside the "about to call slog" code path this is designed for.
func redactURL(rawURL string) string {
	if rawURL == "" {
		return ""
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		return "[unparseable-url]"
	}

	// url.Parse is surprisingly permissive: inputs like "://bogus" or
	// ":::garbage:::" can return err == nil with a zero-value URL. Treat a
	// parse result that has neither scheme nor host nor path nor opaque as
	// unparseable so operators get the sentinel rather than a confusing
	// empty-looking log line.
	if u.Scheme == "" && u.Host == "" && u.Path == "" && u.Opaque == "" {
		return "[unparseable-url]"
	}

	if u.User != nil {
		u.User = url.UserPassword("REDACTED", "REDACTED")
	}

	q := u.Query()
	for k, vs := range q {
		kl := strings.ToLower(k)
		for _, needle := range secretParamSubstrings {
			if strings.Contains(kl, needle) {
				for i := range vs {
					vs[i] = "REDACTED"
				}
				q[k] = vs
				break
			}
		}
	}
	u.RawQuery = q.Encode()

	return u.String()
}
