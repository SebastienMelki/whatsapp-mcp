package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Deterministic clock for signature tests. 1714000000 == 2024-04-24T22:13:20Z.
var sigTestNow = time.Unix(1714000000, 0)

// expectedV1 is the canonical HMAC-SHA256 hex digest over "<ts>." + body using secret.
func expectedV1(t *testing.T, secret string, ts int64, body []byte) string {
	t.Helper()
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(fmt.Sprintf("%d.", ts)))
	_, _ = mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// TestSignPayload_CanonicalHeaderFormat locks the Stripe-style header layout
// "t=<unix>,v1=<hex>". Any drift here is a backward-compat break for every
// signed consumer downstream.
func TestSignPayload_CanonicalHeaderFormat(t *testing.T) {
	secret := "s3cret"
	body := []byte(`{"id":"evt_1","event_type":"message.received"}`)

	header := SignPayload(body, secret, sigTestNow)

	wantV1 := expectedV1(t, secret, sigTestNow.Unix(), body)
	wantHeader := fmt.Sprintf("t=%d,v1=%s", sigTestNow.Unix(), wantV1)
	assert.Equal(t, wantHeader, header)
}

// TestVerifySignature exercises the full accept/reject matrix: canonical
// round-trip, tampered body, tampered v1, stale timestamp, future timestamp,
// malformed header, missing v1, and whitespace tolerance.
func TestVerifySignature(t *testing.T) {
	secret := "s3cret"
	body := []byte(`{"id":"evt_1","event_type":"message.received"}`)
	maxAge := 5 * time.Minute

	goodHeader := SignPayload(body, secret, sigTestNow)

	tests := []struct {
		name       string
		header     func() string
		body       []byte
		wantErrSub string // "" means success
	}{
		{
			name:   "canonical round-trip",
			header: func() string { return goodHeader },
			body:   body,
		},
		{
			name:       "tampered body",
			header:     func() string { return goodHeader },
			body:       []byte(`{"id":"evt_1","event_type":"message.sent"}`),
			wantErrSub: "signature mismatch",
		},
		{
			name: "tampered v1",
			header: func() string {
				// Swap the last hex char.
				h := goodHeader
				last := h[len(h)-1]
				flipped := byte('0')
				if last == '0' {
					flipped = '1'
				}
				return h[:len(h)-1] + string(flipped)
			},
			body:       body,
			wantErrSub: "signature mismatch",
		},
		{
			name: "stale timestamp outside window",
			header: func() string {
				stale := sigTestNow.Add(-10 * time.Minute)
				return SignPayload(body, secret, stale)
			},
			body:       body,
			wantErrSub: "signature timestamp outside acceptable window",
		},
		{
			name: "future timestamp outside window",
			header: func() string {
				future := sigTestNow.Add(10 * time.Minute)
				return SignPayload(body, secret, future)
			},
			body:       body,
			wantErrSub: "signature timestamp outside acceptable window",
		},
		{
			name:       "malformed header bogus",
			header:     func() string { return "bogus" },
			body:       body,
			wantErrSub: "signature header missing t= or v1=",
		},
		{
			name:       "missing v1 only t",
			header:     func() string { return fmt.Sprintf("t=%d", sigTestNow.Unix()) },
			body:       body,
			wantErrSub: "signature header missing t= or v1=",
		},
		{
			name: "whitespace tolerant around pairs",
			header: func() string {
				v1 := expectedV1(t, secret, sigTestNow.Unix(), body)
				return fmt.Sprintf("  t = %d ,  v1 = %s  ", sigTestNow.Unix(), v1)
			},
			body: body,
		},
		{
			name:       "non-numeric timestamp",
			header:     func() string { return "t=notanumber,v1=deadbeef" },
			body:       body,
			wantErrSub: "parse timestamp",
		},
	}

	// Freeze "now" inside Verify by comparing to sigTestNow via the maxAge
	// window around sigTestNow. VerifySignature derives "now" internally from
	// time.Now; tests therefore rely on a maxAge large enough to absorb real
	// wall-clock drift from sigTestNow (which is in the past). To make this
	// deterministic, we use a test-time knob: the stale/future cases build
	// headers relative to sigTestNow and rely on the window check rejecting
	// them. Remaining cases use goodHeader (ts == sigTestNow) plus a huge
	// effective window via the per-test override below.
	//
	// We accept the real-time-dependence for stale/future cases by using a
	// narrow maxAge and constructing the timestamp relative to time.Now
	// instead of sigTestNow for those cases.
	_ = maxAge

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := tc.header()
			var err error
			switch tc.name {
			case "stale timestamp outside window":
				stale := time.Now().Add(-10 * time.Minute)
				hdr := SignPayload(body, secret, stale)
				err = VerifySignature(hdr, secret, tc.body, 5*time.Minute)
			case "future timestamp outside window":
				future := time.Now().Add(10 * time.Minute)
				hdr := SignPayload(body, secret, future)
				err = VerifySignature(hdr, secret, tc.body, 5*time.Minute)
			case "canonical round-trip", "tampered body", "tampered v1", "whitespace tolerant around pairs":
				// Build header relative to time.Now so the window check passes.
				now := time.Now()
				switch tc.name {
				case "tampered v1":
					base := SignPayload(body, secret, now)
					last := base[len(base)-1]
					flipped := byte('0')
					if last == '0' {
						flipped = '1'
					}
					h = base[:len(base)-1] + string(flipped)
				case "whitespace tolerant around pairs":
					v1 := expectedV1(t, secret, now.Unix(), body)
					h = fmt.Sprintf("  t = %d ,  v1 = %s  ", now.Unix(), v1)
				default:
					h = SignPayload(body, secret, now)
				}
				err = VerifySignature(h, secret, tc.body, 5*time.Minute)
			default:
				err = VerifySignature(h, secret, tc.body, 5*time.Minute)
			}

			if tc.wantErrSub == "" {
				assert.NoError(t, err)
			} else {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErrSub)
			}
		})
	}
}
