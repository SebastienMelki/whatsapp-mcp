-- Queries for the call_log table (EVENT-05). Skeleton bodies only — wired into
-- repository methods in subsequent Phase 5 plans.

-- name: SaveCallEvent :exec
INSERT OR REPLACE INTO call_log
  (call_id, chat_jid, caller_jid, event_type, reason, timestamp)
VALUES (?, ?, ?, ?, ?, ?);

-- name: ListCallLog :many
SELECT call_id, chat_jid, caller_jid, event_type, reason, timestamp
FROM call_log
WHERE chat_jid = ?
ORDER BY timestamp DESC
LIMIT ?;
