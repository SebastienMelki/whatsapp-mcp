# Webhook Golden Files

These are normalized webhook delivery payloads used as golden test fixtures
by `integration/webhook_all_categories_test.go` (plan INTEG-05).

## Layout

```
testdata/webhooks/
  <category>/
    <scenario>.json   # one golden per scenario
```

One subdirectory per webhook category (message, receipt, presence, group,
call, chat, label, blocklist, account, newsletter, connection, poll). Each
`.json` file is the post-normalization shape of a real webhook delivery.

## Regenerating Goldens

After bootstrapping the integration suite with real WhatsApp credentials, run:

```bash
go test -tags integration -update -run TestWebhookGoldens ./integration/...
```

This overwrites every golden with the current normalized output from a live run.
Audit the resulting diff before committing — look for any field-shape changes
that would constitute a backward-incompatible webhook API change.

## Normalization Tokens

The normalizer (`integration/harness/normalize.go`) replaces volatile fields
with stable tokens before writing or comparing:

| Token       | Replaces                                    |
|-------------|---------------------------------------------|
| `<TS>`      | Timestamps (timestamp, edited_at, ban_expires, created_at) |
| `<MSG_ID>`  | Message IDs (message_id, target_message_id, id, quoted_message_id) |
| `<JID>`     | WhatsApp JIDs (suffixes: s.whatsapp.net, g.us, lid, broadcast) |
| `<NONCE>`   | Event/correlation IDs (nonce, event_id, correlation_id) |
| `<SIG>`     | HMAC signatures (v1=<hex>) |

Fixture JIDs (primary_jid, second_jid, test_group_jid from `.fixtures.json`)
are substituted to `<FIXTURE_PRIMARY>`, `<FIXTURE_SECOND>`, `<FIXTURE_GROUP>`
before the generic JID regex runs, preventing phone-number leakage.

## CI Safety Gate

Never commit a golden containing a raw phone number. CI enforces:

```bash
! grep -rE '@s\.whatsapp\.net' integration/testdata/
```

If this grep returns results, the normalizer failed to redact a JID.

## Placeholder vs Real Goldens

Files committed here are **placeholders** — they have the correct JSON shape
but use token values rather than real delivery bytes. A developer running the
suite against a real WhatsApp account will overwrite them with live-derived,
normalized goldens via the `-update` flag above.

Placeholders ensure `go vet` and fresh-clone builds succeed without credentials.
