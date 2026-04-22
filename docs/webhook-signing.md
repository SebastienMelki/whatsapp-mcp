# Webhook Signing

whatsapp-mcp signs every webhook delivery with HMAC-SHA-256 via the
`X-WA-Signature` header. This document shows how consumers verify it in Go,
Node.js, and Python.

## Header format

```
X-WA-Signature: t=<unix_seconds>,v1=<hex_digest>
```

`v1 = hex(HMAC_SHA256(secret, "<t>." + raw_body_bytes))`.

Reject signatures older than 5 minutes (or in the future by more than 5 min)
to mitigate replay attacks.

## Secret lifecycle

- `POST /api/webhooks` returns the signing secret exactly **once** in the
  `secret` field of the response body. Store it somewhere durable; subsequent
  `GET /api/webhooks/:id` responses do not include the secret.
- Rotate via `PUT /api/webhooks/:id` with body `{"rotate_secret": true}`.
  The response includes the new secret exactly once.
- `PUT /api/webhooks/:id` with body `{"secret": ""}` is rejected with HTTP 400
  to prevent silent disablement of HMAC signing. Use `rotate_secret: true`
  instead.

## Go

```go
package verify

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

func Verify(header, secret string, body []byte, maxAge time.Duration) error {
    var ts int64
    var v1 string
    for _, part := range strings.Split(header, ",") {
        kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
        if len(kv) != 2 {
            continue
        }
        switch strings.TrimSpace(kv[0]) {
        case "t":
            n, err := strconv.ParseInt(strings.TrimSpace(kv[1]), 10, 64)
            if err != nil {
                return fmt.Errorf("parse t: %w", err)
            }
            ts = n
        case "v1":
            v1 = strings.TrimSpace(kv[1])
        }
    }
    if ts == 0 || v1 == "" {
        return errors.New("missing t or v1")
    }
    skew := time.Since(time.Unix(ts, 0))
    if skew > maxAge || -skew > maxAge {
        return errors.New("stale or future timestamp")
    }
    mac := hmac.New(sha256.New, []byte(secret))
    fmt.Fprintf(mac, "%d.", ts)
    mac.Write(body)
    expected := hex.EncodeToString(mac.Sum(nil))
    if !hmac.Equal([]byte(expected), []byte(v1)) {
        return errors.New("signature mismatch")
    }
    return nil
}
```

## Node.js

```js
const crypto = require('crypto');

function verify(header, secret, body, maxAgeSec = 300) {
  const parts = Object.fromEntries(
    header.split(',').map(p => p.trim().split('=').map(s => s.trim()))
  );
  const t = Number(parts.t);
  const v1 = parts.v1;
  if (!t || !v1) throw new Error('missing t or v1');
  const now = Math.floor(Date.now() / 1000);
  if (Math.abs(now - t) > maxAgeSec) {
    throw new Error('stale or future timestamp');
  }
  const expected = crypto
    .createHmac('sha256', secret)
    .update(`${t}.`)
    .update(body)
    .digest('hex');
  if (!crypto.timingSafeEqual(Buffer.from(expected), Buffer.from(v1))) {
    throw new Error('signature mismatch');
  }
}

module.exports = { verify };
```

## Python

```python
import hmac
import hashlib
import time


def verify(header: str, secret: str, body: bytes, max_age: int = 300) -> None:
    parts = dict(
        p.strip().split('=', 1) for p in header.split(',') if '=' in p
    )
    t = int(parts['t'])
    v1 = parts['v1']
    if abs(int(time.time()) - t) > max_age:
        raise ValueError('stale or future timestamp')
    mac = hmac.new(
        secret.encode(),
        f'{t}.'.encode() + body,
        hashlib.sha256,
    ).hexdigest()
    if not hmac.compare_digest(mac, v1):
        raise ValueError('signature mismatch')
```

## Rotation

Rotate via `PUT /api/webhooks/:id` body `{"rotate_secret": true}`. Response
includes the new secret exactly once. A follow-up `GET /api/webhooks/:id`
never returns the secret.
