## MCP tool goldens

One JSON per MCP tool registered in `mcp/tools.go`. Each file captures the
normalized envelope returned by `MCPTestClient.Call`:

```json
{
  "tool": "<tool-name>",
  "content": "<plain-text handler output>",
  "is_error": false
}
```

The files committed here are **placeholder shapes** intended to be regenerated
against a real WhatsApp account. Regenerate via:

```sh
go test -tags integration -update -run TestMCPAllTools ./integration/...
```

### Pitfalls

- **Never commit a golden containing raw phone numbers.** The harness
  `Normalize` function redacts fixture JIDs to `<JID>` and timestamps/message
  IDs to `<TS>`/`<MSG_ID>`; if a fresh golden contains an `@s.whatsapp.net`,
  `@g.us`, `@lid`, or `@broadcast` suffix on a raw value, the regex missed
  something — fix the normalizer before committing.
- **Coverage audit is a tripwire.** Adding a tool to `mcp/tools.go` without
  adding a row to `TestMCPAllTools` (and a golden here) fails the
  `coverage_audit` subtest with an explicit list of the missing tools.
- These goldens feed DOCS-03 per-tool examples in plan 06-08; keep them small
  and representative.
