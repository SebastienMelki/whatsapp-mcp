# Codebase Concerns

**Analysis Date:** 2026-04-21

## Tech Debt

**Main Function Cleanup:**
- Issue: `main.go` contains multiple TODOs indicating structural debt in the entry point
- Files: `main.go` (lines 49-52)
- Impact: Makes bootstrapping harder to test and modify; mixed concerns (dotenv, services init, endpoint registration)
- Fix approach: Extract environment loading to `config` package, create separate `services` package for initialization, build `http.Handler` configuration in dedicated function

**Large Handler Files:**
- Issue: `whatsapp/handlers.go` (962 lines) and `mcp/resources.go` (952 lines) exceed comfortable maintainability thresholds
- Files: `whatsapp/handlers.go`, `mcp/resources.go`
- Impact: Difficult to test individual handlers; hard to navigate; potential for duplicate logic
- Fix approach: Split by domain (e.g., message handling, media handling, contact handling in separate files); extract resource guides to separate documentation files

**Message Type Detection Scattered:**
- Issue: Message type detection logic repeated in multiple places (lines 248-269 in `handlers.go` has inline checks repeated elsewhere)
- Files: `whatsapp/handlers.go`
- Impact: Inconsistent message type handling across the codebase; bugs in one place don't alert you to similar bugs elsewhere
- Fix approach: Create a centralized `MessageTypeDetector` with consistent helper functions for all message type checks

**Webhook Cleanup Not Automated:**
- Issue: Delivery records grow indefinitely; acknowledged in code but not implemented
- Files: `storage/webhooks.go` (line 324 TODO)
- Impact: Database grows unbounded over time; queries on large webhook_deliveries table will slow down
- Fix approach: Implement configurable retention policy (e.g., `WEBHOOK_DELIVERY_RETENTION_DAYS` env var), add cleanup job to webhook manager that runs periodically

---

## Known Bugs

**Nil Message Handling in History Sync:**
- Symptoms: Skipped messages during history sync with debug message "Skipping nil message in history"
- Files: `whatsapp/handlers.go` (line 243-246)
- Trigger: Deleted or corrupted WhatsApp messages
- Workaround: None; messages are silently skipped (acceptable but should be tracked in metrics)
- Follow-up: Comment indicates uncertainty about root cause—should be investigated and documented when time permits

**Poll Message Events Not Parsed:**
- Symptoms: Poll-related updates are logged but discarded completely
- Files: `whatsapp/handlers.go` (line 878 TODO)
- Trigger: Any message event containing poll updates
- Workaround: Poll messages are skipped; users won't see poll participation changes
- Fix approach: Implement `handlePollUpdate` handler to parse and persist poll participation

---

## Security Considerations

**Default API Key in Production:**
- Risk: If `MCP_API_KEY` environment variable is not set, the server defaults to `"change-me-in-production"`
- Files: `main.go` (lines 61-65)
- Current mitigation: Warning logged to console
- Recommendations:
  - Change default to empty string and refuse to start without explicit key
  - Add startup validation: `if apiKey == "" { log.Fatal("MCP_API_KEY must be set") }`
  - Consider requiring minimum length (e.g., 32 chars) for API keys

**API Key Exposed in URL Path:**
- Risk: API key is passed in URL path `/mcp/{API_KEY}` instead of Authorization header, potentially logged in reverse proxies, server logs, or browser history
- Files: `main.go` (lines 197-217)
- Current mitigation: None
- Recommendations:
  - Accept API key in `Authorization: Bearer {key}` header (more standard)
  - Keep URL-based fallback for backward compatibility but mark as deprecated
  - Add warning in logs when API key is detected in URL path: `log.Warn("API key in URL path is deprecated; use Authorization header")`

**Webhook Secret Not Enforced:**
- Risk: Webhooks can be created with empty or missing secrets, disabling HMAC verification
- Files: `webhook/handler.go` (lines 297 notes this explicitly), `webhook/delivery.go` (line 41 skips signing if no secret)
- Current mitigation: Optional secret field
- Recommendations:
  - Require webhook secrets (generate UUID if not provided)
  - Only skip HMAC verification if explicitly opted-in via flag in registration
  - Add validation: `if req.Secret == "" { req.Secret = uuid.New().String() }`

**No Rate Limiting on Webhook Creation:**
- Risk: Client can create unlimited webhooks via API with no authentication beyond API key
- Files: `webhook/handler.go` (lines 113-151), `main.go` (lines 222-236)
- Current mitigation: None
- Recommendations:
  - Add maximum webhook limit per API key (e.g., 10 webhooks)
  - Add per-IP rate limiting for webhook registration
  - Track webhook creation rate in logs

**SSRF Prevention Incomplete:**
- Risk: `validateURL()` only checks scheme and host but doesn't block private network ranges (e.g., 127.0.0.1, 10.0.0.0/8, 169.254.0.0/16)
- Files: `webhook/handler.go` (lines 65-83)
- Current mitigation: Scheme validation only
- Recommendations:
  - Reject URLs pointing to private/reserved IP ranges: `localhost`, `127.0.0.1`, `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `169.254.0.0/16`, `fc00::/7`
  - Add unit tests for each range

---

## Performance Bottlenecks

**Synchronous Webhook HTTP Requests Can Block Delivery:**
- Problem: While webhooks are processed asynchronously, each HTTP request is synchronous with 10s timeout; if webhook endpoint is slow, workers block
- Files: `webhook/webhook.go` (lines 77-84), `webhook/delivery.go` (lines 18-81)
- Cause: Single `http.Client` with global timeout; no per-request optimization
- Improvement path:
  - Add connection pooling tuning (current values are reasonable but could be optimized per deployment)
  - Consider implementing circuit breaker pattern to fail fast on unreachable endpoints
  - Add timeout jitter to prevent thundering herd on retry

**Group Info Fetching Not Cached Long-Term:**
- Problem: `getGroupInfoCached()` only caches in database within single sync, but repeated calls throughout runtime fetch from API
- Files: `whatsapp/handlers.go` (lines 85-103)
- Cause: Cache is only consulted once; on misses, fetches via API
- Improvement path:
  - Add in-memory TTL cache (e.g., 1 hour) for group names
  - Track API call rate to WhatsApp service and alert if excessive

**Message Search Without Indexes:**
- Problem: `SearchMessagesWithNamesFiltered()` scans full table for glob pattern matching
- Files: `storage/messages.go`, `mcp/handlers.go` (message search endpoints)
- Cause: SQLite full-text search is not used; glob patterns require client-side filtering
- Improvement path:
  - Add FTS5 (Full-Text Search) index for text column if performance becomes issue
  - Profile query execution on databases with 100K+ messages

**Media Download Goroutine Spawning:**
- Problem: History sync spawns one goroutine per media file to download (lines 745-789 in handlers.go)
- Files: `whatsapp/handlers.go` (lines 743-789)
- Cause: Unbounded parallelism during history sync with many media files
- Improvement path:
  - Implement worker pool (e.g., max 5 concurrent downloads)
  - Add backpressure when download queue is full
  - Track goroutine count as metric

---

## Fragile Areas

**Message JID Normalization Complexity:**
- Files: `whatsapp/handlers.go` (lines 43-70), `whatsapp/handlers.go` (lines 46-70)
- Why fragile: Complex logic for converting LID (@lid) to phone number format; LID conversion can fail silently; different logic paths for different JID types
- Safe modification:
  - Add unit tests for each JID type (user PN, user LID, group, broadcast, newsletter)
  - Add integration tests with actual WhatsApp JID formats
  - Document the rationale for each code branch
- Test coverage: Appears to have no dedicated tests for JID normalization

**History Sync Message Batching:**
- Files: `whatsapp/handlers.go` (lines 520-793)
- Why fragile: Large in-memory batches (`allMessages`, `chatMap`, `allMediaMetadata`) before database save; if memory exhausted mid-sync, partial state is lost
- Safe modification:
  - Set explicit memory limits or batch size limits (e.g., save every 1000 messages)
  - Add checkpoints to resume from failures
  - Log batch sizes as they grow
- Test coverage: No apparent integration tests for large history syncs

**Concurrent Goroutine Launch Without Resource Limits:**
- Files: `whatsapp/handlers.go` (lines 423, 745, 785), `webhook/webhook.go` (lines 220)
- Why fragile: Goroutines launched without limit (e.g., one per media download, one per retry backoff)
- Safe modification:
  - Use worker pools with buffered channels for all async work
  - Set GOMAXPROCS or rely on Go runtime for limiting
  - Monitor goroutine count in logs
- Test coverage: No stress tests for high-concurrency scenarios

**Webhook Manager Context Cancellation Race:**
- Files: `webhook/webhook.go` (lines 220-234)
- Why fragile: Retry scheduling uses separate goroutine with select on context; if context is cancelled during backoff, retry may or may not be enqueued
- Safe modification:
  - Ensure all in-flight retries are tracked and completed before Stop() returns
  - Consider using sync.WaitGroup for all scheduled retries
  - Add unit test for Stop() during active retry
- Test coverage: No visible tests for graceful shutdown scenarios

---

## Scaling Limits

**SQLite Concurrent Write Limits:**
- Current capacity: One writer at a time (SQLite WAL mode allows one writer + multiple readers)
- Limit: At high message throughput (>100 messages/sec), write contention will become bottleneck
- Scaling path:
  - Monitor database lock contention (WAL checkpoint times)
  - Migrate to PostgreSQL if throughput exceeds SQLite's capabilities
  - Add write batching to reduce transaction frequency

**Webhook Delivery Queue Bounded by Channel Buffer:**
- Current capacity: 100 events buffered (line 35 in `webhook/config.go`)
- Limit: If webhook processing is slow and 100+ events arrive in burst, new events are dropped
- Scaling path:
  - Make buffer size configurable: `WEBHOOK_QUEUE_SIZE` env var
  - Add monitoring for queue fill level
  - Consider persistent queue (e.g., local database) if reliability is critical

**Media Storage Unbounded:**
- Current capacity: All downloaded media stored on disk
- Limit: Disk will fill on heavy media usage
- Scaling path:
  - Add disk quota enforcement: `MEDIA_STORAGE_LIMIT_GB` env var
  - Implement LRU eviction policy
  - Add cleanup endpoint to delete old media

---

## Dependencies at Risk

**go.mau.fi/whatsmeow Maintained by Single Contributor:**
- Risk: Core WhatsApp client library has limited maintenance; changes to WhatsApp protocol could break compatibility
- Impact: Any breaking change in WhatsApp Web API blocks functionality
- Migration plan:
  - Monitor whatsmeow releases closely
  - Test against latest version regularly
  - Have contingency plan to switch to alternative client if maintenance lapses

**Model Context Protocol (mark3labs/mcp-go) Early Stage:**
- Risk: MCP specification is relatively new; breaking changes possible in minor versions
- Impact: Server may become incompatible with Claude clients on version updates
- Migration plan:
  - Pin mcp-go version explicitly (consider v0.x release strategy as "unstable")
  - Test compatibility with latest Claude client before upgrading

---

## Missing Critical Features

**No Persistent Queue for Webhooks:**
- Problem: If server crashes, in-flight webhook events are lost
- Blocks: Reliable event delivery for downstream systems
- Mitigation: Current implementation logs all deliveries to database but doesn't guarantee delivery
- Fix approach: Store pending events to database before enqueuing, mark as delivered only after confirmed

**No Rate Limiting on Message Search:**
- Problem: Client can execute expensive glob-pattern searches on entire message table without limits
- Blocks: DoS protection; heavy searches can slow down other users
- Fix approach: Add query timeout, result limit per search, per-user request rate limit

**No Message Deletion Handling:**
- Problem: Deleted messages are never removed from database; marked for deletion in WhatsApp but persisted locally
- Blocks: Accurate message count, privacy compliance
- Fix approach: Implement message deletion event handler, add soft-delete flag to messages table

---

## Test Coverage Gaps

**JID Normalization Logic:**
- What's not tested: `normalizeJID()` function with all JID server types (user PN, LID, groups, broadcasts, newsletters)
- Files: `whatsapp/handlers.go` (lines 43-70)
- Risk: Silent bugs when handling edge-case JID formats; LID-to-PN conversion failures
- Priority: High - core to data consistency

**History Sync Batch Processing:**
- What's not tested: Large history syncs (1000+ messages), memory safety during batching, partial failure handling
- Files: `whatsapp/handlers.go` (lines 520-793)
- Risk: Data loss or corruption during large history syncs; no recovery mechanism
- Priority: High - affects data integrity

**Webhook Retry Logic:**
- What's not tested: Exponential backoff correctness, max retry limits, graceful shutdown with pending retries
- Files: `webhook/webhook.go` (lines 220-234), `webhook/delivery.go`
- Risk: Webhooks may be delivered multiple times or not at all; shutdown races
- Priority: Medium - affects reliability of external integrations

**Message Type Detection:**
- What's not tested: All message types (sticker, contact, location, poll, etc.) with actual WhatsApp messages
- Files: `whatsapp/handlers.go` (multiple message type checks)
- Risk: Unhandled message types silently dropped with incorrect type labels
- Priority: Medium - affects data completeness

**Error Conditions:**
- What's not tested: Database connection failures, disk full on media download, network timeouts during history sync, webhook endpoint unreachable
- Files: Throughout codebase
- Risk: Unrecovered errors, unclear failure modes
- Priority: Medium - affects reliability

**Graceful Shutdown:**
- What's not tested: Server shutdown with in-flight webhook deliveries, active media downloads, pending history sync
- Files: `main.go` (lines 271-286), `webhook/webhook.go` (lines 106-127)
- Risk: Data loss, incomplete deliveries, zombie goroutines
- Priority: Medium - affects data safety

---

## Recommendations Summary

**Immediate (Security):**
1. Require API key configuration; fail startup if empty
2. Add private IP range blocking to SSRF validation
3. Require webhook secrets or auto-generate them

**Short-term (Reliability):**
1. Implement webhook delivery record cleanup
2. Add graceful shutdown tests for webhook manager
3. Implement message type detection helper functions

**Medium-term (Maintainability):**
1. Split large handler files (handlers.go, resources.go)
2. Extract main.go initialization to separate packages
3. Add integration tests for history sync scenarios

**Long-term (Scaling):**
1. Add persistence layer for webhook queue
2. Evaluate PostgreSQL migration path
3. Implement media storage quota system

---

*Concerns audit: 2026-04-21*
