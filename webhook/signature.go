package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// SignPayload returns a Stripe-style webhook signature header value for body
// using secret and the given timestamp. The header layout is:
//
//	t=<unix>,v1=<hex>
//
// where v1 = hex(HMAC_SHA256(secret, "<unix>." + body)). The caller is
// responsible for setting this value on the outgoing request as
// "X-WA-Signature".
func SignPayload(body []byte, secret string, now time.Time) string {
	ts := now.Unix()
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = fmt.Fprintf(mac, "%d.", ts)
	_, _ = mac.Write(body)
	v1 := hex.EncodeToString(mac.Sum(nil))
	return fmt.Sprintf("t=%d,v1=%s", ts, v1)
}

// VerifySignature validates a Stripe-style X-WA-Signature header against body
// using secret and a maximum allowable clock skew (maxAge in either direction
// from time.Now). It returns nil on success, or one of:
//
//   - "signature header missing t= or v1=" when either key is absent.
//   - "parse timestamp: ..." when t is not a base-10 int64.
//   - "signature timestamp outside acceptable window" when |now - t| > maxAge.
//   - "signature mismatch" when hex(HMAC_SHA256(secret, "<t>." + body)) != v1.
//
// Comparison uses hmac.Equal for constant-time behavior.
func VerifySignature(header, secret string, body []byte, maxAge time.Duration) error {
	ts, v1, err := parseSignatureHeader(header)
	if err != nil {
		return err
	}

	now := time.Now().Unix()
	delta := now - ts
	if delta < 0 {
		delta = -delta
	}
	if time.Duration(delta)*time.Second > maxAge {
		return errors.New("signature timestamp outside acceptable window")
	}

	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = fmt.Fprintf(mac, "%d.", ts)
	_, _ = mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))

	if !hmac.Equal([]byte(expected), []byte(v1)) {
		return errors.New("signature mismatch")
	}
	return nil
}

// parseSignatureHeader extracts t and v1 from a Stripe-style header value.
// Pairs may appear in any order; whitespace around keys, values, and the
// separating commas is tolerated.
func parseSignatureHeader(h string) (int64, string, error) {
	var (
		ts    int64
		v1    string
		tSeen bool
	)
	for _, part := range strings.Split(h, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		key := strings.TrimSpace(kv[0])
		val := strings.TrimSpace(kv[1])
		switch key {
		case "t":
			n, err := strconv.ParseInt(val, 10, 64)
			if err != nil {
				return 0, "", fmt.Errorf("parse timestamp: %w", err)
			}
			ts = n
			tSeen = true
		case "v1":
			v1 = val
		}
	}
	if !tSeen || v1 == "" {
		return 0, "", errors.New("signature header missing t= or v1=")
	}
	return ts, v1, nil
}
